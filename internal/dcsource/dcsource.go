// Package dcsource 探测 MTProto DC 表的三个来源是否还能用。
//
// 每周体检跑一次：拉取 → 校验 schema → 查端点覆盖，结论只用于「要不要报警」，不改仓库。
// 三个源（KolaFlow 自建 Gist / Surge 官方 / Sukka）schema 相同，判定口径也相同；差别有两处，
// 都用 Source 字段表达，不写进判定逻辑：
//
//   - 只有自建源查新鲜度。它按天生成，停更就是事故；另两个的更新节奏不由本仓决定，
//     拿「几天没变」去判它们只会每周误报。
//   - Sukka 源对数据中心 IP 返 403，GitHub Actions 必然撞上，所以 403 记为提示而非失败。
package dcsource

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// maxBytes 取自 Surge 手册：DC 表响应不得超过 256 KiB。
const maxBytes = 256 << 10

// maxLossRatio 是周检端点漂移的容忍比例。与发布时的日间护栏同口径：
// help.getConfig 每天有 5 条上下采样抖动，超过 30% 才算「表被腰斩」。
const maxLossRatio = 0.30

const userAgent = "KolaFlow-dcsource-health/1.0 (+https://github.com/KolaFlow/catalog)"

// Source 是一个 DC 表来源。
type Source struct {
	Name string
	URL  string
	// MaxAge > 0 时校验表里 date 的年龄；0 表示不查。
	MaxAge time.Duration
	// Tolerate 是「在这个环境下本来就可能出现」的状态码 → 说明，只记提示，不算失败。
	Tolerate map[int]string
	// CheckRepo 为 true 时，把该源的响应与 Options.RepoTable 交叉核对（发布必须同时写两份）。
	CheckRepo bool
}

// Sources 是每周体检的对象，顺序即报告顺序。
var Sources = []Source{
	{
		Name:      "自建 Gist",
		URL:       "https://gist.githubusercontent.com/BaiduriYe/1565d5b87627c08ef425f3afc717a774/raw/mtproto-dc-config.json",
		MaxAge:    72 * time.Hour,
		CheckRepo: true,
	},
	{
		Name: "Surge 官方",
		URL:  "https://raw.githubusercontent.com/surge-networks/MTProtoDCConfigGenerator/refs/heads/main/mtproto-dc-config.json",
	},
	{
		Name: "Sukka",
		URL:  "https://ruleset.skk.moe/Internal/mtproto-dc-config.json",
		// 该源对数据中心 IP 直接 403，拿 Actions 的出口去判它永远是红的
		Tolerate: map[int]string{http.StatusForbidden: "对数据中心 IP 返 403，Actions 环境无法判定"},
	},
}

// ExpectedDCs 是 Telegram 生产环境的五个 DC。表里整段漏掉任何一个，
// 落在这个 DC 的账号就连不上；只查「已出现 DC 是否缺 IPv4」发现不了这种缺失。
var ExpectedDCs = []int{1, 2, 3, 4, 5}

// Options 控制一次检查。
type Options struct {
	Client  *http.Client
	Sources []Source
	Now     time.Time
	// RepoTable 是仓库 dc/mtproto-dc-config.json 的原始字节；nil 表示跳过交叉核对。
	// 发布工作流把同一份字节同时写进仓库与 Gist，两份必须一致——只更新一边就是半发布。
	RepoTable []byte
	// Baseline 是 7 天前的 DC 表；nil 表示跳过端点漂移检查。
	Baseline []byte
}

// Endpoint 是表里的一条端点。
type Endpoint struct {
	ID   int
	IP   netip.Addr
	Port int
}

// Report 是一个源的检查结果。
type Report struct {
	Name      string
	URL       string
	Status    int
	Endpoints int
	IPv4      int
	IPv6      int
	DCs       []int
	MissingDC []int
	MissingV4 []int
	Date      time.Time
	Age       time.Duration
	// RepoChecked 表示这次响应与 Options.RepoTable 做过交叉核对（不论是否一致）。
	RepoChecked bool
	// BaselineChecked 表示做过 7 天前基线比较；Lost / Total / Added 是端点集合差。
	BaselineChecked bool
	BaselineLost    int
	BaselineTotal   int
	BaselineAdded   int
	Problems        []string
	Notes           []string
}

type table struct {
	Version *int       `json:"version"`
	Date    int64      `json:"date"`
	Options []endpoint `json:"options"`
}

type endpoint struct {
	ID    int    `json:"id"`
	IP    string `json:"ip"`
	Port  int    `json:"port"`
	Flags int    `json:"flags"`
}

// Run 依次检查每个源。单个源失败只记入该源的 Problems，不返回 error——
// 调用方按汇总后的 Problems 决定是否报警。
func Run(options Options) Result {
	sources := options.Sources
	if len(sources) == 0 {
		sources = Sources
	}
	client := options.Client
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	now := options.Now
	if now.IsZero() {
		now = time.Now()
	}

	result := Result{}
	for _, source := range sources {
		status, body, err := fetch(client, source.URL)
		report := Report{Name: source.Name, URL: source.URL, Status: status}
		switch {
		case err != nil:
			report.Problems = append(report.Problems, fmt.Sprintf("%s：请求失败（%s）", source.Name, err))
		case status != http.StatusOK:
			if note, ok := source.Tolerate[status]; ok {
				report.Notes = append(report.Notes, fmt.Sprintf("%s：HTTP %d（%s）", source.Name, status, note))
				break
			}
			report.Problems = append(report.Problems, fmt.Sprintf("%s：HTTP %d", source.Name, status))
		default:
			// 超限响应交给 analyse 报，别拿一份被截断的 body 去做交叉核对。
			if source.CheckRepo && options.RepoTable != nil && len(body) <= maxBytes {
				report.RepoChecked = true
				if mismatch := comparePublished(options.RepoTable, body); mismatch != "" {
					report.Problems = append(report.Problems, fmt.Sprintf("%s：%s", source.Name, mismatch))
				}
			}
			analyse(&report, body, source, now, ExpectedDCs)
			if source.CheckRepo && options.Baseline != nil && len(body) <= maxBytes {
				drift := compareBaseline(options.Baseline, body)
				report.BaselineChecked = drift.ok
				report.BaselineLost = drift.lost
				report.BaselineTotal = drift.total
				report.BaselineAdded = drift.added
				switch {
				case drift.err != "":
					report.Problems = append(report.Problems, fmt.Sprintf("%s：%s", source.Name, drift.err))
				case drift.ok && float64(drift.lost)/float64(drift.total) > maxLossRatio:
					report.Problems = append(report.Problems,
						fmt.Sprintf("%s：与 7 天前基线相比丢失 %d/%d 条（%.0f%%），超过 %.0f%%",
							source.Name, drift.lost, drift.total, 100*float64(drift.lost)/float64(drift.total), 100*maxLossRatio))
				}
			}
		}
		result.Reports = append(result.Reports, report)
	}
	return result
}

func fetch(client *http.Client, url string) (int, []byte, error) {
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	// 多读一个字节即可判定超限，不必把 256 KiB 以上的响应整个读进内存
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, body, nil
}

// publishedTable 是交叉核对用的规范化视图：只保留 date 与端点集合，
// 忽略字段顺序、空白与 IPv6 写法差异。
type publishedTable struct {
	date      int64
	endpoints map[string]struct{}
}

// parsePublished 把一份表规整成可比较的集合。IP 用 netip 归一，flags 参与比较：
// flags 变了意味着端点的能力位变了，不能算同一份发布。
func parsePublished(body []byte) (publishedTable, error) {
	var doc table
	if err := json.Unmarshal(body, &doc); err != nil {
		return publishedTable{}, fmt.Errorf("不是合法 JSON")
	}
	if doc.Version == nil || *doc.Version != 1 {
		return publishedTable{}, fmt.Errorf("version 不是 1")
	}
	out := publishedTable{date: doc.Date, endpoints: make(map[string]struct{}, len(doc.Options))}
	invalid := 0
	for _, item := range doc.Options {
		addr, err := netip.ParseAddr(strings.TrimSpace(item.IP))
		if item.ID <= 0 || err != nil || item.Port < 1 || item.Port > 65535 {
			invalid++
			continue
		}
		out.endpoints[fmt.Sprintf("%d|%s|%d|%d", item.ID, addr.String(), item.Port, item.Flags)] = struct{}{}
	}
	if invalid > 0 {
		return publishedTable{}, fmt.Errorf("%d 条端点不完整", invalid)
	}
	if len(out.endpoints) == 0 {
		return publishedTable{}, fmt.Errorf("没有任何端点")
	}
	return out, nil
}

// comparePublished 比较仓库里的表与自建 Gist 的响应。
// 远端格式错误不在这里报——analyse 已经会报，避免同一个问题出现两次。
func comparePublished(local, remote []byte) string {
	want, err := parsePublished(local)
	if err != nil {
		return "仓库 dc/ 表不可用：" + err.Error()
	}
	got, err := parsePublished(remote)
	if err != nil {
		return ""
	}

	var parts []string
	if want.date != got.date {
		parts = append(parts, fmt.Sprintf("date 不同（Gist %s / 仓库 %s）", utcStamp(got.date), utcStamp(want.date)))
	}
	missing, extra := 0, 0
	for key := range want.endpoints {
		if _, ok := got.endpoints[key]; !ok {
			missing++
		}
	}
	for key := range got.endpoints {
		if _, ok := want.endpoints[key]; !ok {
			extra++
		}
	}
	if missing > 0 || extra > 0 {
		parts = append(parts, fmt.Sprintf("Gist 少 %d 条 / 多 %d 条", missing, extra))
	}
	if len(parts) == 0 {
		return ""
	}
	return "与仓库 dc/ 不一致：" + strings.Join(parts, "；")
}

func utcStamp(sec int64) string {
	if sec <= 0 {
		return "无 date"
	}
	return time.Unix(sec, 0).UTC().Format("2006-01-02 15:04")
}

// VerifyBytes 校验两份表是否语义一致（date + 端点集合，含 flags）。
// 与 comparePublished 不同：对照表本身不可用时必须报错，而不是静默跳过——
// 发布后校验不能把「Gist 返回坏 JSON」当成「没有差异」。
func VerifyBytes(local, remote []byte) error {
	if _, err := parsePublished(remote); err != nil {
		return fmt.Errorf("对照表不可用：%w", err)
	}
	if diff := comparePublished(local, remote); diff != "" {
		return errors.New(diff)
	}
	return nil
}

// VerifyURL 拉取 url 并与 local 比对。HTTP 非 200、超过 256 KiB、JSON 非法都报错。
func VerifyURL(client *http.Client, local []byte, url string) error {
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	status, body, err := fetch(client, url)
	if err != nil {
		return fmt.Errorf("拉取 %s 失败：%w", url, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("拉取 %s 返回 HTTP %d", url, status)
	}
	if len(body) > maxBytes {
		return fmt.Errorf("%s 超过 256 KiB", url)
	}
	return VerifyBytes(local, body)
}

// drift 是「当前表相对 7 天前基线」的端点集合差。
type drift struct {
	ok    bool
	lost  int
	total int
	added int
	err   string
}

// compareBaseline 只比较自建 Gist 当前响应与 7 天前基线。当前表格式错误交给 analyse 报，
// 这里不重复；基线坏了则必须报——没有基线就不能假装「没有漂移」。
func compareBaseline(baseline, current []byte) drift {
	base, err := parsePublished(baseline)
	if err != nil {
		return drift{err: "基线表不可用：" + err.Error()}
	}
	cur, err := parsePublished(current)
	if err != nil {
		return drift{}
	}
	out := drift{ok: true, total: len(base.endpoints)}
	for key := range base.endpoints {
		if _, stillThere := cur.endpoints[key]; !stillThere {
			out.lost++
		}
	}
	for key := range cur.endpoints {
		if _, existed := base.endpoints[key]; !existed {
			out.added++
		}
	}
	return out
}

// analyse 校验一份 200 响应，并填好端点统计与问题清单。
func analyse(report *Report, body []byte, source Source, now time.Time, expected []int) {
	if len(body) > maxBytes {
		report.Problems = append(report.Problems, fmt.Sprintf("%s：响应超过 256 KiB", source.Name))
		return
	}
	var doc table
	if err := json.Unmarshal(body, &doc); err != nil {
		report.Problems = append(report.Problems, fmt.Sprintf("%s：不是合法 JSON（%v）", source.Name, err))
		return
	}
	if doc.Version == nil || *doc.Version != 1 {
		report.Problems = append(report.Problems, fmt.Sprintf("%s：version 应为 1，实际为 %s", source.Name, versionText(doc.Version)))
		return
	}

	invalid := 0
	hasV4 := make(map[int]struct{})
	for _, item := range doc.Options {
		addr, err := netip.ParseAddr(strings.TrimSpace(item.IP))
		if item.ID <= 0 || err != nil || item.Port < 1 || item.Port > 65535 {
			invalid++
			continue
		}
		report.Endpoints++
		if addr.Is4() || addr.Is4In6() {
			report.IPv4++
			hasV4[item.ID] = struct{}{}
		} else {
			report.IPv6++
		}
		report.DCs = append(report.DCs, item.ID)
	}
	if invalid > 0 {
		report.Problems = append(report.Problems, fmt.Sprintf("%s：%d 条端点缺少合法的 id / ip / port", source.Name, invalid))
	}
	if report.Endpoints == 0 {
		report.Problems = append(report.Problems, fmt.Sprintf("%s：没有任何可用端点", source.Name))
		return
	}

	slices.Sort(report.DCs)
	report.DCs = slices.Compact(report.DCs)
	for _, id := range expected {
		if !slices.Contains(report.DCs, id) {
			report.MissingDC = append(report.MissingDC, id)
		}
	}
	if len(report.MissingDC) > 0 {
		report.Problems = append(report.Problems,
			fmt.Sprintf("%s：%s 完全缺失（表不完整，落在这些 DC 的账号会连不上）", source.Name, DCList(report.MissingDC)))
	}
	for _, id := range report.DCs {
		if _, ok := hasV4[id]; !ok {
			report.MissingV4 = append(report.MissingV4, id)
		}
	}
	if len(report.MissingV4) > 0 {
		report.Problems = append(report.Problems,
			fmt.Sprintf("%s：%s 没有 IPv4 端点（IPV6=false 的用户会连不上）", source.Name, DCList(report.MissingV4)))
	}
	if report.IPv6 == 0 {
		report.Problems = append(report.Problems,
			fmt.Sprintf("%s：没有任何 IPv6 端点（IPV6=true 的用户会连不上）", source.Name))
	}

	if doc.Date > 0 {
		report.Date = time.Unix(doc.Date, 0).UTC()
		report.Age = now.Sub(report.Date)
	}
	if source.MaxAge <= 0 {
		return
	}
	switch {
	case doc.Date <= 0:
		report.Problems = append(report.Problems, fmt.Sprintf("%s：表里没有 date 字段，无法判断新鲜度", source.Name))
	case report.Age > source.MaxAge:
		report.Problems = append(report.Problems,
			fmt.Sprintf("%s：表已 %s 未更新（上限 %s）", source.Name, humanAge(report.Age), humanAge(source.MaxAge)))
	}
}

// Result 是全部源的检查结果。
type Result struct {
	Reports []Report
}

// Problems 汇总所有失败项。
func (r Result) Problems() []string {
	var out []string
	for _, report := range r.Reports {
		out = append(out, report.Problems...)
	}
	return out
}

// Notes 汇总所有提示项（已知限制，不算失败）。
func (r Result) Notes() []string {
	var out []string
	for _, report := range r.Reports {
		out = append(out, report.Notes...)
	}
	return out
}

// Render 生成纯文本报告。
func (r Result) Render() string {
	var b strings.Builder
	b.WriteString("DC 源可用性（只读探测 · 三个源 schema 相同）\n")
	fmt.Fprintf(&b, "检查 %d 个源\n\n", len(r.Reports))
	for _, report := range r.Reports {
		fmt.Fprintf(&b, "  %-10s %3d  %s\n", report.Name, report.Status, summarise(report))
	}

	problems := r.Problems()
	b.WriteString("\n[失败项]\n")
	if len(problems) == 0 {
		b.WriteString("  （无）\n")
	}
	for _, problem := range problems {
		b.WriteString("  - " + problem + "\n")
	}

	notes := r.Notes()
	if len(notes) > 0 {
		b.WriteString("\n[提示项]（已知限制，不计入失败）\n")
		for _, note := range notes {
			b.WriteString("  - " + note + "\n")
		}
	}
	b.WriteString("\n本工具只读探测，不改仓库、不发通知；通知由定时任务按退出码发送。\n")
	return b.String()
}

func summarise(report Report) string {
	if report.Endpoints == 0 {
		return "—"
	}
	parts := []string{
		fmt.Sprintf("%d 端点（v4 %d / v6 %d）", report.Endpoints, report.IPv4, report.IPv6),
		DCList(report.DCs),
	}
	if report.MissingDC != nil {
		parts = append(parts, "缺 DC："+DCList(report.MissingDC))
	}
	if report.MissingV4 != nil {
		parts = append(parts, "缺 IPv4："+DCList(report.MissingV4))
	}
	if !report.Date.IsZero() {
		parts = append(parts, "表龄 "+humanAge(report.Age))
	}
	if report.RepoChecked {
		parts = append(parts, "已核对仓库 dc/")
	}
	if report.BaselineChecked {
		parts = append(parts, fmt.Sprintf("较 7 天前 -%d/+%d", report.BaselineLost, report.BaselineAdded))
	}
	return strings.Join(parts, " · ")
}

// DCList 把连续编号压成区间：1,2,3,4,5 → DC 1–5；缺号则原样列出。
func DCList(dcs []int) string {
	if len(dcs) == 0 {
		return "无 DC"
	}
	contiguous := true
	for i, id := range dcs {
		if i > 0 && id != dcs[i-1]+1 {
			contiguous = false
			break
		}
	}
	if contiguous && len(dcs) > 1 {
		return fmt.Sprintf("DC %d–%d", dcs[0], dcs[len(dcs)-1])
	}
	text := make([]string, 0, len(dcs))
	for _, id := range dcs {
		text = append(text, fmt.Sprint(id))
	}
	return "DC " + strings.Join(text, "、")
}

func versionText(version *int) string {
	if version == nil {
		return "缺失"
	}
	return fmt.Sprint(*version)
}

func humanAge(age time.Duration) string {
	if age < time.Minute {
		return "不足 1 分钟"
	}
	if age < 48*time.Hour {
		return fmt.Sprintf("%d 小时", int(age.Hours()))
	}
	return fmt.Sprintf("%d 天", int(age.Hours()/24))
}

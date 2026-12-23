// Package upstream 只读采集上游 Surge 模块快照，并与本地同源模块做域名级覆盖比对。
// 用于 #149 试运行影子线 S1：不写仓库、不开 issue、不发通知、不调用模型，
// 也不据此改变任何 REJECT / DIRECT 结论。
package upstream

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// DefaultBaseURL 用 GitHub contents API 而不是 raw 域名：本机与 CI 都可达，
// 响应里自带 git blob SHA，正好用于 #149 要求的「比对 sha 与 #!desc」。
const DefaultBaseURL = "https://api.github.com/repos/zhiaon/Modules/contents/"

const userAgent = "KolaFlow-upstream-watch/1.0 (+https://github.com/KolaFlow/catalog)"

// Module 是一条「上游文件 → 本地模块」映射。Local 为空表示本地无同源模块，
// 只采集快照，不做域名覆盖判断。
type Module struct {
	Name  string `json:"name"`
	Local string `json:"local,omitempty"`
}

// Modules 只是「上游文件 → 本地模块」的覆盖比对映射，不是监控清单。
// 监控对象由 contents 目录列表动态发现（见 Run）：上游新增模块自动纳入采集，
// 改名/删除按「消失 + 新增」报变更；映射缺失只影响覆盖比对，不影响发现。
var Modules = []Module{
	{Name: "dnslite.sgmodule"},
	{Name: "dnsrefresh.sgmodule"},
	{Name: "fanqie.sgmodule", Local: "番茄小说去广告.sgmodule"},
	{Name: "hongguo.sgmodule", Local: "红果短剧去广告.sgmodule"},
	{Name: "ikuuu.sgmodule"},
	{Name: "ipinfo.sgmodule"},
	{Name: "jichang.sgmodule", Local: "机场流量面板.sgmodule"},
	{Name: "qimao.sgmodule"},
	{Name: "streaming.sgmodule"},
}

// Snapshot 是一个上游模块的采集结果。
type Snapshot struct {
	BlobSHA string `json:"sha"`
	Desc    string `json:"desc"`
	Domains int    `json:"domains"`
	// Content 是忽略空行、注释与行尾空白后的内容指纹。
	// 注释/格式改动只改 BlobSHA，不改 Content，避免为无意义改动开 issue。
	Content string `json:"content,omitempty"`
}

// Baseline 是随仓库提交的人工核定基线，影子运行时只读。
type Baseline struct {
	Modules map[string]Snapshot `json:"modules"`
}

// Options 控制一次采集。UpdateBaseline 只允许开发期人工调用，
// 影子 job 不传该开关，因此运行时零写入。
type Options struct {
	BaseURL        string
	Token          string
	Client         *http.Client
	ModulesDir     string
	BaselinePath   string
	Out            string
	UpdateBaseline bool
}

// Result 是一次影子采集的全部结论，全部只用于打印。
type Result struct {
	Snapshots map[string]Snapshot
	Changes   []string
	Cosmetic  []string
	Uncovered map[string][]string
	Failures  []string
}

// DOMAIN-WILDCARD 不能漏：上游 fanqie V1.24 新增的 lf-fe*.fqnovelstatic.com
// 就是这种写法，正是 #149 待决的那一条。DOMAIN-SET 指向规则集文件，不参与域名比对。
var domainLine = regexp.MustCompile(`^(DOMAIN|DOMAIN-SUFFIX|DOMAIN-KEYWORD|DOMAIN-WILDCARD),`)

// Entry 保留规则类型：本地模块大量用 DOMAIN-KEYWORD / DOMAIN-SUFFIX 压缩
// 同族域名，只按值比较会把已覆盖的条目误报成未覆盖。
type Entry struct {
	Kind  string
	Value string
}

// ParseDesc 取模块头的 #!desc 全文；没有则返回空串。
func ParseDesc(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "#!desc="); ok {
			return after
		}
	}
	return ""
}

// DomainEntries 抽出域名规则并去重排序，保留类型供 Covered 使用。
func DomainEntries(text string) []Entry {
	seen := make(map[string]struct{})
	var entries []Entry
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		if !domainLine.MatchString(line) {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		entry := Entry{Kind: strings.TrimSpace(parts[0]), Value: strings.TrimSpace(parts[1])}
		if entry.Value == "" {
			continue
		}
		key := entry.Kind + "," + entry.Value
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b Entry) int {
		if c := strings.Compare(a.Value, b.Value); c != 0 {
			return c
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return entries
}

// Covered 按 Surge 规则语义判断上游某条是否已被本地条目覆盖：
// DOMAIN 精确 / DOMAIN-SUFFIX 后缀 / DOMAIN-KEYWORD 子串，本地带 * 时按通配匹配。
// 只做「本地规则覆盖上游条目」的单向判断，上游的宽规则不会被本地精确条目反向覆盖。
func Covered(target Entry, local []Entry) bool {
	for _, rule := range local {
		if strings.Contains(rule.Value, "*") {
			if wildcardMatch(rule.Value, target.Value) {
				return true
			}
			continue
		}
		switch rule.Kind {
		case "DOMAIN-KEYWORD":
			if strings.Contains(strings.ToLower(target.Value), strings.ToLower(rule.Value)) {
				return true
			}
		case "DOMAIN-SUFFIX":
			lower := strings.ToLower(target.Value)
			suffix := strings.ToLower(rule.Value)
			if lower == suffix || strings.HasSuffix(lower, "."+suffix) {
				return true
			}
		default:
			if strings.EqualFold(target.Value, rule.Value) {
				return true
			}
		}
	}
	return false
}

func wildcardMatch(pattern, value string) bool {
	if !strings.Contains(pattern, "*") {
		return strings.EqualFold(pattern, value)
	}
	var expr strings.Builder
	expr.WriteString("(?i)^")
	for i, part := range strings.Split(pattern, "*") {
		if i > 0 {
			expr.WriteString(".*")
		}
		expr.WriteString(regexp.QuoteMeta(part))
	}
	expr.WriteString("$")
	re, err := regexp.Compile(expr.String())
	if err != nil {
		return false
	}
	return re.MatchString(value)
}

type apiResponse struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
	SHA      string `json:"sha"`
}

type dirEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func get(client *http.Client, url, token string) (int, []byte) {
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, nil
	}
	return response.StatusCode, body
}

// listModules 用 contents 目录列表发现上游 .sgmodule 全集（排序后返回）。
// 监控对象不再硬编码：上游新增第 10 个模块也能被采集到。
func listModules(client *http.Client, baseURL, token string) ([]string, int) {
	status, body := get(client, baseURL, token)
	if status != http.StatusOK {
		return nil, status
	}
	var entries []dirEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, status
	}
	var names []string
	for _, entry := range entries {
		// 条目名来自上游响应，含路径分隔符的一律丢弃，避免拼出基址之外的请求路径。
		if entry.Type != "file" || !strings.HasSuffix(entry.Name, ".sgmodule") || strings.ContainsAny(entry.Name, "/\\") {
			continue
		}
		names = append(names, entry.Name)
	}
	slices.Sort(names)
	return names, status
}

func fetch(client *http.Client, url, token string) (int, string, string) {
	status, body := get(client, url, token)
	if status != http.StatusOK {
		return status, "", ""
	}
	var payload apiResponse
	if err := json.Unmarshal(body, &payload); err != nil || payload.Encoding != "base64" {
		return status, "", ""
	}
	clean := strings.NewReplacer("\n", "", "\r", "", " ", "").Replace(payload.Content)
	decoded, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return status, "", ""
	}
	return status, payload.SHA, string(decoded)
}

// Run 采集上游快照、比对人工基线、输出同源模块未覆盖条目。
// 单个模块失败只记入 Failures，不返回错误，保证影子 job 不阻断任何门禁。
func Run(options Options) (Result, error) {
	baseURL := options.BaseURL
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	client := options.Client
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}

	result := Result{
		Snapshots: make(map[string]Snapshot),
		Uncovered: make(map[string][]string),
	}
	baseline := Baseline{Modules: make(map[string]Snapshot)}
	if raw, err := os.ReadFile(options.BaselinePath); err == nil {
		if err := json.Unmarshal(raw, &baseline); err != nil {
			return result, fmt.Errorf("上游基线解析失败：%w", err)
		}
	}

	// 监控对象 = 上游目录全集，不是硬编码清单：新增模块自动纳入，
	// 改名/删除表现为「消失 + 新增」，两者都进 Changes、都会开 issue。
	listed, status := listModules(client, baseURL, options.Token)
	if listed == nil {
		result.Failures = append(result.Failures, fmt.Sprintf("目录列表：HTTP %d", status))
	}
	localFor := make(map[string]string, len(Modules))
	for _, module := range Modules {
		localFor[module.Name] = module.Local
	}

	for _, name := range listed {
		fileURL, err := url.Parse(baseURL)
		if err != nil {
			result.Failures = append(result.Failures, fmt.Sprintf("%s：无效采集地址", name))
			continue
		}
		fileURL.Path = strings.TrimRight(fileURL.Path, "/") + "/" + name
		status, blobSHA, text := fetch(client, fileURL.String(), options.Token)
		if status != http.StatusOK || text == "" {
			result.Failures = append(result.Failures, fmt.Sprintf("%s：HTTP %d", name, status))
			continue
		}
		entries := DomainEntries(text)
		snapshot := buildSnapshot(text, blobSHA, len(entries))
		result.Snapshots[name] = snapshot
		compareSnapshot(&result, baseline, name, snapshot)

		local := localFor[name]
		if local == "" || options.ModulesDir == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(options.ModulesDir, local))
		if err != nil {
			result.Failures = append(result.Failures, fmt.Sprintf("%s：本地映射 %s 读取失败", name, local))
			continue
		}
		localEntries := DomainEntries(string(raw))
		for _, entry := range entries {
			if !Covered(entry, localEntries) {
				result.Uncovered[name] = append(result.Uncovered[name], entry.Kind+","+entry.Value)
			}
		}
	}
	// 目录列表采集失败（listed 为 nil）时不能把基线模块判成「消失」，
	// 否则故障报告会伪装成上游删除。
	if listed != nil {
		reportRemoved(&result, listed, baseline)
	}

	// 采集不完整时保留人工核定基线，避免把网络故障写成模块删除。
	if options.UpdateBaseline && len(result.Failures) == 0 {
		payload, err := json.MarshalIndent(Baseline{Modules: result.Snapshots}, "", "  ")
		if err != nil {
			return result, err
		}
		if err := os.WriteFile(options.BaselinePath, append(payload, '\n'), 0o644); err != nil {
			return result, err
		}
	}

	report := Render(result)
	fmt.Print(report)
	if options.Out != "" {
		if err := os.WriteFile(options.Out, []byte(report), 0o644); err != nil {
			return result, err
		}
	}
	return result, nil
}

func buildSnapshot(text, blobSHA string, domains int) Snapshot {
	return Snapshot{
		BlobSHA: blobSHA,
		Desc:    ParseDesc(text),
		Domains: domains,
		Content: contentFingerprint(text),
	}
}

// contentFingerprint 忽略空行、以 # 开头的注释行（#! 指令除外）与行尾空白，
// 其余逐行原样参与哈希。这样只改注释不会开 issue，而 [Script]、[MITM]、规则改动会被发现。
//
// 口径刻意保守：`;` 注释与缩进变化都算内容变化。改这个函数必须同步重新生成
// rulesets/upstream-baseline.json 的 content 指纹，否则下一周每个模块都会报「内容变化」。
// TestContentFingerprintScope 锁住了这条边界。
func contentFingerprint(text string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || (strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "#!")) {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// reportRemoved 把「基线里有、上游目录里没有」的模块报为实质变更。
// 上游改名或删除模块时 contents API 对旧名返回 404，若只按失败处理，
// job 每周变红却永远不开 issue，不满足 #149「变化自动出现在 issue 里」的验收。
func reportRemoved(result *Result, listed []string, baseline Baseline) {
	present := make(map[string]struct{}, len(listed))
	for _, name := range listed {
		present[name] = struct{}{}
	}
	var removed []string
	for name := range baseline.Modules {
		if _, ok := present[name]; !ok {
			removed = append(removed, name)
		}
	}
	slices.Sort(removed)
	for _, name := range removed {
		result.Changes = append(result.Changes, name+"：上游目录中消失（基线仍有快照，可能改名或删除）")
	}
}

func compareSnapshot(result *Result, baseline Baseline, name string, current Snapshot) {
	old, known := baseline.Modules[name]
	switch {
	case !known:
		result.Changes = append(result.Changes, name+"：基线缺失（上游新增或首次采集），本次仅采集")
	case old.Content != "" && old.Content != current.Content:
		result.Changes = append(result.Changes, fmt.Sprintf("%s：内容变化（sha %s → %s）", name, short(old.BlobSHA), short(current.BlobSHA)))
	case old.Content == "" && old.BlobSHA != current.BlobSHA:
		result.Changes = append(result.Changes, fmt.Sprintf("%s：内容变化（旧基线无指纹，按 sha 判定 %s → %s）", name, short(old.BlobSHA), short(current.BlobSHA)))
	case old.BlobSHA != current.BlobSHA:
		result.Cosmetic = append(result.Cosmetic, fmt.Sprintf("%s：仅格式/注释变化（sha %s → %s）", name, short(old.BlobSHA), short(current.BlobSHA)))
	}
	// #!desc 是上游唯一写给人看的版本号（V1.24 这类），单独列一行，
	// 免得接手人只看到 sha 还得自己点进上游对比。
	if known && old.Desc != current.Desc {
		result.Changes = append(result.Changes, fmt.Sprintf("%s：#!desc 「%s」→「%s」", name, old.Desc, current.Desc))
	}
}

// SelfTest 用内置夹具验证两条判定：内容变化进 issue、纯注释变化不进 issue。
// 供 CI 每次运行，不必等上游真实更新才能验证这条路径。
func SelfTest() error {
	const oldText = "#!name=示例\n#!desc=V1\n[Rule]\nDOMAIN,ads.example.com,REJECT\n"
	const newText = "#!name=示例\n#!desc=V1\n[Rule]\nDOMAIN,ads.example.com,REJECT\nDOMAIN-SUFFIX,tracker.example.com,REJECT\n"
	const cosmeticText = "#!name=示例\n#!desc=V1\n# 只是注释\n[Rule]\nDOMAIN,ads.example.com,REJECT\n"

	baseline := Baseline{Modules: map[string]Snapshot{"demo.sgmodule": buildSnapshot(oldText, "aaaaaaaaaa", 1)}}

	changed := Result{Snapshots: map[string]Snapshot{}}
	compareSnapshot(&changed, baseline, "demo.sgmodule", buildSnapshot(newText, "bbbbbbbbbb", 2))
	if len(changed.Changes) != 1 || len(changed.Cosmetic) != 0 {
		return fmt.Errorf("自检失败：内容变化应为 1 条实质变更，得到 changes=%v cosmetic=%v", changed.Changes, changed.Cosmetic)
	}
	if !strings.Contains(Render(changed), "内容变化") {
		return fmt.Errorf("自检失败：报告里没有「内容变化」")
	}

	cosmetic := Result{Snapshots: map[string]Snapshot{}}
	compareSnapshot(&cosmetic, baseline, "demo.sgmodule", buildSnapshot(cosmeticText, "cccccccccc", 1))
	if len(cosmetic.Changes) != 0 || len(cosmetic.Cosmetic) != 1 {
		return fmt.Errorf("自检失败：仅注释变化不应算实质变更，得到 changes=%v cosmetic=%v", cosmetic.Changes, cosmetic.Cosmetic)
	}

	// 三向对比的「消失」一路：基线里有、目录里没有的模块必须进 Changes，
	// 否则上游改名/删除只会让 job 变红而不开 issue。
	removed := Result{Snapshots: map[string]Snapshot{}}
	reportRemoved(&removed, []string{"demo.sgmodule"}, Baseline{Modules: map[string]Snapshot{
		"demo.sgmodule": {}, "gone.sgmodule": {},
	}})
	if len(removed.Changes) != 1 || !strings.Contains(removed.Changes[0], "gone.sgmodule") || !strings.Contains(removed.Changes[0], "消失") {
		return fmt.Errorf("自检失败：基线中消失的模块应报 1 条变更，得到 %v", removed.Changes)
	}
	return nil
}

func short(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

// Render 生成纯文本报告。未覆盖条目只列出、不下「应补入」的结论。
func Render(result Result) string {
	var b strings.Builder
	b.WriteString("上游模块变更哨兵（只读 · 零模型调用）\n")
	b.WriteString("数据源：GitHub contents API（目录列表发现模块全集）；口径：按 DOMAIN / DOMAIN-SUFFIX / DOMAIN-KEYWORD / DOMAIN-WILDCARD 语义判断覆盖\n\n")

	b.WriteString("[采集]\n")
	names := make([]string, 0, len(result.Snapshots))
	for name := range result.Snapshots {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		snapshot := result.Snapshots[name]
		fmt.Fprintf(&b, "  %-24s sha=%-10s  域名 %d 条\n", name, short(snapshot.BlobSHA), snapshot.Domains)
	}

	b.WriteString("\n[相对基线的变化]\n")
	if len(result.Changes) == 0 {
		b.WriteString("  （无）\n")
	}
	for _, change := range result.Changes {
		b.WriteString("  - " + change + "\n")
	}

	b.WriteString("\n[仅格式/注释变化]（不计入 issue）\n")
	if len(result.Cosmetic) == 0 {
		b.WriteString("  （无）\n")
	}
	for _, change := range result.Cosmetic {
		b.WriteString("  - " + change + "\n")
	}

	b.WriteString("\n[同源模块未覆盖域名]（只报告，不代表应补入；补入需同一份抓包回归）\n")
	var mapped []Module
	for _, module := range Modules {
		if module.Local != "" {
			mapped = append(mapped, module)
		}
	}
	for _, module := range mapped {
		if _, ok := result.Snapshots[module.Name]; !ok {
			continue
		}
		missing := result.Uncovered[module.Name]
		fmt.Fprintf(&b, "  %s → %s：上游 %d 条 / 未覆盖 %d 条\n", module.Name, module.Local, result.Snapshots[module.Name].Domains, len(missing))
		for _, entry := range missing {
			b.WriteString("      " + entry + "\n")
		}
	}

	b.WriteString("\n[采集失败]\n")
	if len(result.Failures) == 0 {
		b.WriteString("  （无）\n")
	}
	for _, failure := range result.Failures {
		b.WriteString("  - " + failure + "\n")
	}
	b.WriteString("\n本工具不改写仓库、不发通知、不调用模型；issue 由定时任务按退出码创建。\n")
	return b.String()
}

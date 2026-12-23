// Package mtprotodc 处理 Surge 的 MTProto DC 表：把 help.getConfig 的原始产物规整成
// 可发布的形态，发布前做一次体检，并支持与原始/第三方表比对。
//
// 为什么要在产物层规整：help.getConfig 返回的 IPv6 是展开写法
// （2001:0b28:f23d:f001:0000:0000:0000:000a），而生成器内置的 bootstrap 表用 RFC 5952
// 压缩写法（2001:b28:f23d:f001::a）。两串不相等，生成器的 merge_endpoint 就匹配不上，
// 同一个端点被写成两条：一条 flags=1（API 原件）、一条 flags=17（补上了 STATIC 位）。
// 上游修这个问题的 PR（surge-networks/MTProtoDCConfigGenerator#1）至今没合并，所以在
// 产物层补一次。同一套折叠还会顺手合掉「同址同端口、只有 flags 不同」的备份条目。
//
// 归一化是幂等的：已经规整过的表再跑一遍不会变。上游哪天合并了 #1，本包退化为空操作。
package mtprotodc

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"
)

// DC option 的标志位，取值见 Telegram 的 DcOption。
const (
	FlagIPv6     = 1 << 0
	FlagMedia    = 1 << 1
	FlagTCPO     = 1 << 2
	FlagCDN      = 1 << 3
	FlagStatic   = 1 << 4
	FlagThisPort = 1 << 5
	FlagSecret   = 1 << 10
)

// functionalMask 是会改变端点行为的位。这些位不同的两条即使地址相同也是不同端点，
// 不能折叠，所以参与匹配键（与上游 merge_endpoint 的 functional_flags 同一口径）。
const functionalMask = FlagMedia | FlagTCPO | FlagCDN

// 发布前体检的底线。低于这些数字基本可以断定抓取出了问题，宁可这天不发。
const (
	minTotal = 15
	minIPv4  = 8
	minIPv6  = 4
)

// Option 是 dc_options 里的一条。字段顺序与序列化顺序保持一致——生成器用 BTreeMap 输出，
// 键是字母序的，跟着排能让仓库里的 diff 只体现真正的数据变化。
type Option struct {
	Flags  int    `json:"flags"`
	ID     int    `json:"id"`
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Secret string `json:"secret,omitempty"`
}

// Config 是 Surge dc-config-url 认的顶层结构。
type Config struct {
	Date    int64    `json:"date"`
	Expires int64    `json:"expires"`
	Options []Option `json:"options"`
	ThisDC  int      `json:"this_dc"`
	Version int      `json:"version"`
}

// Stats 记录一次规整做了什么，便于写进 CI 摘要与提交正文。
type Stats struct {
	Before    int // 规整前的条目数
	After     int // 规整后的条目数
	Rewritten int // 被改写成压缩写法的 IPv6 地址数
}

// Collapsed 返回被折叠掉的条目数。
func (s Stats) Collapsed() int { return s.Before - s.After }

// Endpoint 是比对用的端点标识：只看 (DC 编号, 规范地址, 端口)，忽略 flags 与 secret，
// 因为它们会让「同一个端点」在两侧被写成不同形状。
type Endpoint struct {
	ID   int
	IP   string
	Port int
}

func (e Endpoint) String() string { return fmt.Sprintf("DC%d %s:%d", e.ID, e.IP, e.Port) }

// CanonicalIP 把地址归一成 RFC 5952 的压缩写法。IPv4 与无法解析的输入原样返回——
// 生成器可能哪天开始返回主机名，那时不该因为它崩掉。
func CanonicalIP(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	return addr.String()
}

// Normalize 归一地址写法并折叠重复端点，保持首次出现的顺序。
func Normalize(cfg Config) (Config, Stats) {
	type key struct {
		id     int
		ip     string
		port   int
		secret string
		flags  int
	}

	stats := Stats{Before: len(cfg.Options)}
	merged := make(map[key]int, len(cfg.Options))
	options := make([]Option, 0, len(cfg.Options))

	for _, option := range cfg.Options {
		canonical := CanonicalIP(option.IP)
		if canonical != option.IP {
			stats.Rewritten++
		}

		k := key{
			id:     option.ID,
			ip:     canonical,
			port:   option.Port,
			secret: option.Secret,
			flags:  option.Flags & functionalMask,
		}
		if at, ok := merged[k]; ok {
			options[at].Flags |= option.Flags
			continue
		}

		option.IP = canonical
		merged[k] = len(options)
		options = append(options, option)
	}

	cfg.Options = options
	stats.After = len(options)
	return cfg, stats
}

// Endpoints 返回端点集合，用来确认规整没有删掉任何地址，也用来跨表比对。
func Endpoints(cfg Config) map[Endpoint]struct{} {
	set := make(map[Endpoint]struct{}, len(cfg.Options))
	for _, option := range cfg.Options {
		set[Endpoint{ID: option.ID, IP: CanonicalIP(option.IP), Port: option.Port}] = struct{}{}
	}
	return set
}

// Diff 返回两份表的端点差异，各按 (DC, 地址, 端口) 排序。
func Diff(left, right Config) (onlyLeft, onlyRight []Endpoint) {
	a, b := Endpoints(left), Endpoints(right)
	for endpoint := range a {
		if _, ok := b[endpoint]; !ok {
			onlyLeft = append(onlyLeft, endpoint)
		}
	}
	for endpoint := range b {
		if _, ok := a[endpoint]; !ok {
			onlyRight = append(onlyRight, endpoint)
		}
	}
	slices.SortFunc(onlyLeft, compareEndpoint)
	slices.SortFunc(onlyRight, compareEndpoint)
	return onlyLeft, onlyRight
}

func compareEndpoint(x, y Endpoint) int {
	return cmp.Or(
		cmp.Compare(x.ID, y.ID),
		cmp.Compare(x.IP, y.IP),
		cmp.Compare(x.Port, y.Port),
	)
}

// Report 是一次体检的结果。
type Report struct {
	IPv4  int
	IPv6  int
	Ports []int
	PerDC map[int][2]int // DC 编号 → [IPv4 数, IPv6 数]
}

// Validate 检查一张表是否够格发布。返回的 error 直接写给人看。
func Validate(cfg Config) (Report, error) {
	report := Report{PerDC: make(map[int][2]int)}
	if len(cfg.Options) == 0 {
		return report, fmt.Errorf("options 为空")
	}

	seen := make(map[Endpoint]struct{}, len(cfg.Options))
	ports := make(map[int]struct{})

	for _, option := range cfg.Options {
		canonical := CanonicalIP(option.IP)
		if _, err := netip.ParseAddr(canonical); err != nil {
			return report, fmt.Errorf("DC%d 的地址不合法：%q", option.ID, option.IP)
		}
		if option.Port <= 0 || option.Port > 65535 {
			return report, fmt.Errorf("DC%d 的端口不合法：%d", option.ID, option.Port)
		}

		endpoint := Endpoint{ID: option.ID, IP: canonical, Port: option.Port}
		if _, ok := seen[endpoint]; ok {
			return report, fmt.Errorf("折叠后仍有重复端点：%s", endpoint)
		}
		seen[endpoint] = struct{}{}
		ports[option.Port] = struct{}{}

		counts := report.PerDC[option.ID]
		if strings.Contains(canonical, ":") {
			report.IPv6++
			counts[1]++
		} else {
			report.IPv4++
			counts[0]++
		}
		report.PerDC[option.ID] = counts
	}

	report.Ports = slices.Sorted(maps.Keys(ports))

	if total := len(cfg.Options); total < minTotal {
		return report, fmt.Errorf("端点只有 %d 条，低于 %d", total, minTotal)
	}
	if report.IPv4 < minIPv4 {
		return report, fmt.Errorf("IPv4 只有 %d 条，低于 %d", report.IPv4, minIPv4)
	}
	if report.IPv6 < minIPv6 {
		return report, fmt.Errorf("IPv6 只有 %d 条，低于 %d", report.IPv6, minIPv6)
	}
	for dc := range 5 {
		if report.PerDC[dc+1][0] < 1 {
			return report, fmt.Errorf("DC%d 没有 IPv4 端点", dc+1)
		}
	}
	return report, nil
}

// Summary 把体检结果渲染成 Markdown，直接进 CI 的 step summary。
func Summary(cfg Config, stats Stats, report Report) string {
	var b strings.Builder

	ports := make([]string, len(report.Ports))
	for i, port := range report.Ports {
		ports[i] = fmt.Sprint(port)
	}

	fmt.Fprintf(&b, "- 端点 **%d** 条（IPv4 %d / IPv6 %d）｜端口 [%s]\n",
		len(cfg.Options), report.IPv4, report.IPv6, strings.Join(ports, " "))
	fmt.Fprintf(&b, "- `date`：%d ｜ `this_dc`：%d\n", cfg.Date, cfg.ThisDC)
	fmt.Fprintf(&b, "- 规整：%d 条 → %d 条（折叠 %d，改写 %d 个 IPv6 写法）\n",
		stats.Before, stats.After, stats.Collapsed(), stats.Rewritten)

	parts := make([]string, 0, len(report.PerDC))
	for _, id := range slices.Sorted(maps.Keys(report.PerDC)) {
		counts := report.PerDC[id]
		parts = append(parts, fmt.Sprintf("DC%d %d+%d", id, counts[0], counts[1]))
	}
	fmt.Fprintf(&b, "- 按 DC（IPv4+IPv6）：%s\n", strings.Join(parts, " ｜ "))

	return b.String()
}

// WriteDiff 把一组端点差异写成 Markdown 列表；limit 为 0 表示不截断。
func WriteDiff(w io.Writer, leftLabel, rightLabel string, left, right []Endpoint, limit int) {
	fmt.Fprintf(w, "- %s %d 条 ｜ %s %d 条\n\n", leftLabel, len(left), rightLabel, len(right))

	emit := func(label string, endpoints []Endpoint) {
		for i, endpoint := range endpoints {
			if limit > 0 && i == limit {
				fmt.Fprintf(w, "  - …… 其余 %d 条略\n", len(endpoints)-limit)
				return
			}
			fmt.Fprintf(w, "  - %s：%s\n", label, endpoint)
		}
	}
	emit(leftLabel, left)
	emit(rightLabel, right)
}

// Fetch 读一张表：既接受本地路径，也接受 http(s) URL。
func Fetch(source string) (Config, error) {
	if !strings.HasPrefix(source, "http://") && !strings.HasPrefix(source, "https://") {
		return Load(source)
	}

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(source)
	if err != nil {
		return Config{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Config{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var cfg Config
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("解析 %s 失败：%w", source, err)
	}
	return cfg, nil
}

// Load 读一张本地表。
func Load(path string) (Config, error) {
	var cfg Config
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("解析 %s 失败：%w", path, err)
	}
	return cfg, nil
}

// Save 写一张表，缩进 2 空格并以换行结尾——仓库里这份文件是给人看 diff 的。
func Save(path string, cfg Config) error {
	var buf strings.Builder
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(cfg); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(buf.String()), 0o644)
}

// RejectError 表示「数据本身不合格」，与用法/IO 错误区分开：main 把它映射成退出码 2，
// 定时任务据此判定「这次抓取有问题」而不是「命令打错了」。见 Run。
type RejectError struct{ Err error }

func (e RejectError) Error() string { return e.Err.Error() }
func (e RejectError) Unwrap() error { return e.Err }

// rejectf 生成一个 RejectError。
func rejectf(format string, args ...any) error {
	return RejectError{Err: fmt.Errorf(format, args...)}
}

// defaultMaxLoss 是与上一版比对时允许丢失的端点比例。
//
// 不能定得太紧：help.getConfig 返回的是**当次抽到的样本**，实测同一天三次抓取的 live IPv4
// 各不相同（DC1 .51/.53/.54、DC5 .135/.108/.192），日与日之间本来就有 5 条上下的自然抖动，
// 占 22 条的 23%。所以护栏只拦「事故」——表被腰斩、某个 DC 整体消失、抓取只拿到一半；
// 采样抖动放行，但每次都会把新增/丢失条数打进 step summary，连着几天单向缩水时人能看见。
const defaultMaxLoss = 0.30

// Drift 是本版与上一版的端点差异。
type Drift struct {
	Baseline int        // 上一版端点数
	Lost     []Endpoint // 上一版有、本版没有
	Added    []Endpoint // 本版新增
	Allowed  int        // 本次允许丢失的上限
}

// Exceeded 表示丢失数超过容忍上限。
func (d Drift) Exceeded() bool { return len(d.Lost) > d.Allowed }

// Compare 按比例 maxLoss 计算与上一版的漂移。上限至少给 1 条——基线只有几条时，
// 按比例算出来的 0 会让任何一次正常变化都变成事故。
func Compare(baseline, current Config, maxLoss float64) Drift {
	added, lost := Diff(current, baseline)
	allowed := max(int(math.Floor(maxLoss*float64(len(Endpoints(baseline))))), 1)
	return Drift{Baseline: len(Endpoints(baseline)), Lost: lost, Added: added, Allowed: allowed}
}

// Run 是 normalize-dc 子命令的入口。
//
//	normalize-dc --in RAW --out FILE [--baseline PREV] [--max-loss 0.3]
//	            [--pre-merge PRE] [--other SRC] [--verbose]
//	normalize-dc --check FILE
//
// 统计与差异打到 stdout（CI 直接追加到 step summary）。数据不合格返回 RejectError
// （退出码 2），参数与读写错误返回普通 error（退出码 1）。
func Run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("normalize-dc", flag.ContinueOnError)
	in := flags.String("in", "", "生成器输出的表（会被规整）")
	out := flags.String("out", "", "写出的规范化表（留空则不写）")
	check := flags.String("check", "", "只体检指定文件，不规整也不写出")
	baseline := flags.String("baseline", "", "可选：上一版已发布的表，用于漂移护栏")
	maxLoss := flags.Float64("max-loss", defaultMaxLoss, "漂移护栏：相对上一版允许丢失的端点比例")
	pre := flags.String("pre-merge", "", "可选：合并前的原始 help.getConfig 结果，用于对比合并这一步的增删")
	other := flags.String("other", "", "可选：第三方同 schema 表（路径或 URL），用于比对端点集合")
	verbose := flags.Bool("verbose", false, "差异逐条列出，不截断")
	if err := flags.Parse(args); err != nil {
		return err
	}

	if *check != "" {
		cfg, err := Load(*check)
		if err != nil {
			return err
		}
		report, err := Validate(cfg)
		if err != nil {
			return RejectError{Err: err}
		}
		fmt.Fprint(stdout, Summary(cfg, Stats{Before: len(cfg.Options), After: len(cfg.Options)}, report))
		return nil
	}

	if *in == "" {
		return fmt.Errorf("至少给一个 --in 或 --check")
	}

	original, err := Load(*in)
	if err != nil {
		return err
	}

	normalized, stats := Normalize(original)

	// 防误删：折叠只能合并「同一端点」，地址集合一个都不能少。少一个就说明匹配键把不该并的
	// 并了（例如同地址同端口出现了两个不同 secret）。这一关在写盘前，与下面 Validate 的重复
	// 端点检查是重复的两道闸——宁可多一道，也不要在线上发一份少了端点的表。
	if lost := len(Endpoints(original)) - len(Endpoints(normalized)); lost > 0 {
		return rejectf("规整后端点少了 %d 个，拒绝写出", lost)
	}

	report, err := Validate(normalized)
	if err != nil {
		return RejectError{Err: fmt.Errorf("体检不通过：%w", err)}
	}

	fmt.Fprint(stdout, Summary(normalized, stats, report))

	limit := 10
	if *verbose {
		limit = 0
	}

	// 漂移护栏：与上一版已发布的表比。Validate 的阈值是绝对的（总数够不够、每个 DC 有没有
	// IPv4），拦不住「条数还够但结构塌了一半」；这里按比例兜住事故，采样抖动照上游记。
	if *baseline != "" {
		previous, err := Load(*baseline)
		if err != nil {
			return fmt.Errorf("读基线失败：%w", err)
		}
		drift := Compare(previous, normalized, *maxLoss)
		fmt.Fprint(stdout, "\n### 与上一版对比\n\n")
		fmt.Fprintf(stdout, "- 上一版 %d 条 → 本版 %d 条 ｜ 新增 %d ｜ 丢失 %d（容忍上限 %d）\n",
			drift.Baseline, len(Endpoints(normalized)), len(drift.Added), len(drift.Lost), drift.Allowed)
		for i, endpoint := range drift.Lost {
			if limit > 0 && i == limit {
				fmt.Fprintf(stdout, "  - …… 其余 %d 条丢失略\n", len(drift.Lost)-limit)
				break
			}
			fmt.Fprintf(stdout, "  - 丢失：%s\n", endpoint)
		}
		if drift.Exceeded() {
			return rejectf("端点比上一版少了 %d 条，超过容忍上限 %d，拒绝写出", len(drift.Lost), drift.Allowed)
		}
	}

	if *out != "" {
		if err := Save(*out, normalized); err != nil {
			return err
		}
	}

	if *pre != "" {
		before, err := Load(*pre)
		if err != nil {
			fmt.Fprintf(stdout, "- 合并前对比跳过：%v\n", err)
		} else {
			// 比的是「合并后（未规整）」与「合并前」，看的是生成器合并这一步增删了什么
			onlyMerged, onlyRaw := Diff(original, before)
			fmt.Fprint(stdout, "\n### 合并前后差异\n\n")
			WriteDiff(stdout, "合并新增", "合并丢失", onlyMerged, onlyRaw, limit)
		}
	}

	if *other != "" {
		third, err := Fetch(*other)
		if err != nil {
			fmt.Fprintf(stdout, "\n### 与第三方源比对\n\n拉取失败：`%v`\n", err)
			return nil
		}
		onlyUs, onlyThem := Diff(normalized, third)
		fmt.Fprint(stdout, "\n### 与第三方源比对\n\n")
		fmt.Fprintf(stdout, "- 对方 `date`：%d ｜ 端点 %d 条（按地址归并后 %d 条）\n",
			third.Date, len(third.Options), len(Endpoints(third)))
		fmt.Fprintf(stdout, "- 双方归并后：本方 %d 条 ｜ 对方 %d 条 ｜ 集合相同：**%t**\n\n",
			len(Endpoints(normalized)), len(Endpoints(third)),
			len(onlyUs) == 0 && len(onlyThem) == 0)
		WriteDiff(stdout, "仅本方", "仅对方", onlyUs, onlyThem, limit)
	}

	return nil
}

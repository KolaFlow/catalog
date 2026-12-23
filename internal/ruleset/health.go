// Package ruleset 检查 profile 引用的外部规则集是否健康。
package ruleset

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Entry 是一个规则集的体检结果，字段顺序与基线文件保持一致（按字母序）。
type Entry struct {
	Lines  int            `json:"lines"`
	SHA256 string         `json:"sha256"`
	Status int            `json:"status"`
	Types  map[string]int `json:"types"`
}

// Baseline 是基线文件结构。
type Baseline struct {
	Rulesets map[string]Entry `json:"rulesets"`
}

// Options 控制一次检查。
type Options struct {
	ProfileDir     string
	BaselinePath   string
	Threshold      float64
	FailOnGrowth   bool // 条目数增长超过阈值也算失败；默认只记提示
	UpdateBaseline bool
	OutputPath     string
	Client         *http.Client
}

const userAgent = "KolaFlow-ruleset-health/1.0 (+https://github.com/KolaFlow/catalog)"

// CollectURLs 从 profile 里抽出所有外部 RULE-SET 地址，保持出现顺序并去重。
func CollectURLs(profileDir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(profileDir, "*.conf"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)

	seen := make(map[string]struct{})
	var urls []string
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "RULE-SET,") {
				continue
			}
			parts := strings.Split(line, ",")
			if len(parts) < 2 {
				continue
			}
			value := strings.TrimSpace(parts[1])
			if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
				continue
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			urls = append(urls, value)
		}
	}
	return urls, nil
}

// Summarise 统计条目数、规则类型与内容哈希。
func Summarise(text string) Entry {
	entry := Entry{Types: make(map[string]int)}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.ContainsRune("#;/", rune(line[0])) {
			continue
		}
		entry.Lines++
		kind := strings.ToUpper(strings.TrimSpace(strings.Split(line, ",")[0]))
		entry.Types[kind]++
	}
	sum := sha256.Sum256([]byte(text))
	entry.SHA256 = hex.EncodeToString(sum[:])
	return entry
}

func fetch(client *http.Client, url string) (int, string) {
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, ""
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		fmt.Fprintf(os.Stderr, "  ! 请求失败：%v\n", err)
		return 0, ""
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, ""
	}
	return response.StatusCode, string(body)
}

// Run 执行检查，返回发现的问题；问题是空表示健康。
func Run(options Options) ([]string, error) {
	client := options.Client
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}

	baseline := Baseline{Rulesets: map[string]Entry{}}
	if raw, err := os.ReadFile(options.BaselinePath); err == nil {
		if err := json.Unmarshal(raw, &baseline); err != nil {
			return nil, fmt.Errorf("基线文件解析失败: %w", err)
		}
	}

	var urls []string
	if options.ProfileDir != "" {
		var err error
		urls, err = CollectURLs(options.ProfileDir)
		if err != nil {
			return nil, err
		}
		if len(urls) == 0 {
			return nil, errors.New("profile 里没有找到外部 RULE-SET 引用")
		}
	} else {
		for url := range baseline.Rulesets {
			urls = append(urls, url)
		}
		slices.Sort(urls)
		if len(urls) == 0 {
			return nil, errors.New("基线文件里没有找到待检查的规则集 URL")
		}
	}

	current := Baseline{Rulesets: make(map[string]Entry, len(urls))}
	var problems []string

	fmt.Printf("检查 %d 个规则集\n\n", len(urls))
	for _, url := range urls {
		status, text := fetch(client, url)
		entry := Entry{Status: status}
		if text != "" {
			entry = Summarise(text)
			entry.Status = status
		}
		current.Rulesets[url] = entry

		line := fmt.Sprintf("%3d  %6d 条  %s", entry.Status, entry.Lines, url)
		if entry.Status != http.StatusOK || entry.Lines == 0 {
			problems = append(problems, fmt.Sprintf("%s：HTTP %d，%d 条", url, entry.Status, entry.Lines))
			fmt.Printf("  ✗ %s\n", line)
			continue
		}

		old, hasOld := baseline.Rulesets[url]
		if !hasOld {
			fmt.Printf("  ? %s  （基线缺失，请用 --update-baseline 补）\n", line)
			continue
		}
		problem, note := compare(url, old, entry, options.Threshold, options.FailOnGrowth)
		if problem != "" {
			problems = append(problems, problem)
			fmt.Printf("  ✗ %s  （%s）\n", line, strings.TrimPrefix(problem, url+"："))
			continue
		}
		if note != "" {
			fmt.Printf("  ↑ %s  （%s）\n", line, note)
			continue
		}
		if entry.SHA256 == old.SHA256 {
			fmt.Printf("  = %s  （未变化）\n", line)
		} else {
			fmt.Printf("  ✓ %s\n", line)
		}
	}

	if options.UpdateBaseline {
		payload, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(options.BaselinePath, append(payload, '\n'), 0o644); err != nil {
			return nil, err
		}
		fmt.Printf("\n基线已更新：%s\n", options.BaselinePath)
	}

	if len(problems) > 0 {
		fmt.Printf("\n发现 %d 个问题：\n", len(problems))
		for _, item := range problems {
			fmt.Printf("  - %s\n", item)
		}
		if options.OutputPath != "" {
			_ = os.WriteFile(options.OutputPath, []byte(strings.Join(problems, "\n")), 0o644)
		}
		return problems, nil
	}

	fmt.Println("\n全部正常")
	return nil, nil
}

// compare 判定一个规则集相对基线的结果。
// problem 非空表示失败项，会随 --out 写进通知清单；note 非空表示「只提示」，
// 目前只有一种情况：条目数增长超过阈值且没有开启 FailOnGrowth。
// 结构变化（出现新规则类型）优先于条目数判定——上游改结构时条目数往往同时变化，
// 报「新类型」比报「涨了 34%」更能指向真正原因。
func compare(url string, old, current Entry, threshold float64, failOnGrowth bool) (problem, note string) {
	if fresh := newTypes(old.Types, current.Types); len(fresh) > 0 {
		return fmt.Sprintf("%s：出现新规则类型 %s", url, strings.Join(fresh, ", ")), ""
	}
	if old.Lines <= 0 {
		return "", ""
	}
	drift := float64(current.Lines-old.Lines) / float64(old.Lines)
	switch {
	case drift < -threshold:
		// 下跌意味着上游清理或文件被截断，两种都要人看一眼。
		return fmt.Sprintf("%s：条目数 %d → %d（%+.0f%%）", url, old.Lines, current.Lines, drift*100), ""
	case drift > threshold:
		// 增长是 AI 规则集的常态（新增服务 IP），默认只提示、不判失败。
		if failOnGrowth {
			return fmt.Sprintf("%s：条目数 %d → %d（%+.0f%%）", url, old.Lines, current.Lines, drift*100), ""
		}
		return "", fmt.Sprintf("增长 %+.0f%%，仅提示", drift*100)
	}
	return "", ""
}

func newTypes(old, current map[string]int) []string {
	var fresh []string
	for kind := range current {
		if _, ok := old[kind]; !ok {
			fresh = append(fresh, kind)
		}
	}
	slices.Sort(fresh)
	return fresh
}

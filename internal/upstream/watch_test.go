package upstream

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDesc(t *testing.T) {
	text := "#!name=测试\n#!desc=V1.24：新增条目\n#!author=someone\n"
	if got := ParseDesc(text); got != "V1.24：新增条目" {
		t.Fatalf("ParseDesc = %q", got)
	}
	if got := ParseDesc("#!name=测试\n[Rule]\n"); got != "" {
		t.Fatalf("缺少 desc 应返回空串，实际 %q", got)
	}
}

func TestDomainEntriesDedupAndSkip(t *testing.T) {
	text := "# 注释\n[Rule]\nDOMAIN,b.com,REJECT\nDOMAIN,a.com,DIRECT\nDOMAIN,b.com,REJECT\nDOMAIN-SUFFIX,c.com,REJECT\nDOMAIN-KEYWORD,ad,REJECT\nDOMAIN-WILDCARD,lf-fe*.fqnovelstatic.com,REJECT\nDOMAIN-SET,https://example/set.list,REJECT\nPROCESS-NAME,xyz\n; 分号注释\n"
	entries := DomainEntries(text)
	want := []Entry{
		{Kind: "DOMAIN", Value: "a.com"},
		{Kind: "DOMAIN-KEYWORD", Value: "ad"},
		{Kind: "DOMAIN", Value: "b.com"},
		{Kind: "DOMAIN-SUFFIX", Value: "c.com"},
		// V1.24 那条是 DOMAIN-WILDCARD，不能漏；DOMAIN-SET 不参与比对
		{Kind: "DOMAIN-WILDCARD", Value: "lf-fe*.fqnovelstatic.com"},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries = %v, want %v", entries, want)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Fatalf("entries[%d] = %v, want %v", i, entries[i], want[i])
		}
	}
}

func TestCoveredByRuleKind(t *testing.T) {
	local := []Entry{
		{Kind: "DOMAIN", Value: "a.com"},
		{Kind: "DOMAIN-SUFFIX", Value: "toutiaocloud.com"},
		{Kind: "DOMAIN-KEYWORD", Value: "applog-l"},
		{Kind: "DOMAIN", Value: "log*-applog*.fqnovel.com"},
	}
	cases := []struct {
		target Entry
		want   bool
	}{
		{Entry{Kind: "DOMAIN", Value: "a.com"}, true},
		{Entry{Kind: "DOMAIN", Value: "A.COM"}, true},
		{Entry{Kind: "DOMAIN", Value: "mon.toutiaocloud.com"}, true},
		{Entry{Kind: "DOMAIN", Value: "applog-lf.fqnovel.com"}, true},
		{Entry{Kind: "DOMAIN", Value: "log-sn-applog-hl.fqnovel.com"}, true},
		{Entry{Kind: "DOMAIN", Value: "lf-fe1.fqnovelstatic.com"}, false},
		{Entry{Kind: "DOMAIN", Value: "unrelated.example"}, false},
	}
	for _, tc := range cases {
		if got := Covered(tc.target, local); got != tc.want {
			t.Fatalf("Covered(%v) = %v, want %v", tc.target, got, tc.want)
		}
	}
	// 上游宽规则不应被本地精确条目反向判为已覆盖
	wide := Entry{Kind: "DOMAIN", Value: "log*-applog*.fqnovel.com"}
	if Covered(wide, []Entry{{Kind: "DOMAIN", Value: "log-sn-applog-hl.fqnovel.com"}}) {
		t.Fatal("上游通配条目被误判为已覆盖")
	}
}

func TestRunShadowWithMockAPI(t *testing.T) {
	fixture := map[string]string{
		"dnslite.sgmodule":    "#!desc=dns\n[Rule]\n",
		"dnsrefresh.sgmodule": "#!desc=dns refresh\n[Rule]\n",
		"fanqie.sgmodule":     "#!desc=V1.24：新增 lf-fe\n[Rule]\nDOMAIN,a.com,REJECT\nDOMAIN,lf-fe*.fqnovelstatic.com,REJECT\n",
		"hongguo.sgmodule":    "#!desc=V1.0 纯域名\n[Rule]\nDOMAIN,a.com,REJECT\nDOMAIN,mon.toutiaocloud.com,REJECT\n",
		"ikuuu.sgmodule":      "#!desc=V1.1\n[Rule]\n",
		"ipinfo.sgmodule":     "#!desc=ipinfo\n[Rule]\n",
		"jichang.sgmodule":    "#!desc=panel\n[Rule]\nDOMAIN,a.com,DIRECT\n",
		"qimao.sgmodule":      "#!desc=qimao\n[Rule]\n",
		"streaming.sgmodule":  "#!desc=streaming\n[Rule]\n",
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		if name == "/" || name == "." {
			// contents 目录列表：混入非模块文件与目录项，验证只取 .sgmodule 文件
			entries := []map[string]string{{"name": "README.md", "type": "file"}, {"name": "subdir", "type": "dir"}}
			for file := range fixture {
				entries = append(entries, map[string]string{"name": file, "type": "file"})
			}
			_ = json.NewEncoder(w).Encode(entries)
			return
		}
		text, ok := fixture[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// GitHub 的 blob SHA 随内容变化，mock 也按内容算，才能同时验证 sha 与 desc 变化
		sum := sha256.Sum256([]byte(text))
		_ = json.NewEncoder(w).Encode(map[string]string{
			"content":  base64.StdEncoding.EncodeToString([]byte(text)),
			"encoding": "base64",
			"sha":      hex.EncodeToString(sum[:]),
		})
	}))
	defer server.Close()

	dir := t.TempDir()
	modulesDir := filepath.Join(dir, "modules")
	if err := os.MkdirAll(modulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	locals := map[string]string{
		"番茄小说去广告.sgmodule": "#!desc=local\n[Ruleset x]\nDOMAIN,a.com\n",
		"红果短剧去广告.sgmodule": "#!desc=local\n[Ruleset x]\nDOMAIN,a.com\n",
		"机场流量面板.sgmodule":  "#!desc=local\n[Rule]\nDOMAIN,a.com,DIRECT\n",
	}
	for name, text := range locals {
		if err := os.WriteFile(filepath.Join(modulesDir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	options := Options{
		BaseURL:      server.URL + "/",
		Client:       server.Client(),
		ModulesDir:   modulesDir,
		BaselinePath: filepath.Join(dir, "upstream-baseline.json"),
	}

	// 首次人工核定基线（开发期动作，影子 job 不传 UpdateBaseline）
	if _, err := Run(Options{BaseURL: options.BaseURL, Client: options.Client, ModulesDir: options.ModulesDir, BaselinePath: options.BaselinePath, UpdateBaseline: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(options.BaselinePath); err != nil {
		t.Fatal("应生成基线文件")
	}

	result, err := Run(options)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Snapshots) != 9 {
		t.Fatalf("采集模块数 = %d, want 9", len(result.Snapshots))
	}
	if len(result.Changes) != 0 {
		t.Fatalf("基线一致时不应有变化，实际 %v", result.Changes)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("不应有采集失败，实际 %v", result.Failures)
	}
	if missing := result.Uncovered["fanqie.sgmodule"]; len(missing) != 1 || missing[0] != "DOMAIN,lf-fe*.fqnovelstatic.com" {
		t.Fatalf("番茄未覆盖 = %v", missing)
	}
	if missing := result.Uncovered["hongguo.sgmodule"]; len(missing) != 1 || missing[0] != "DOMAIN,mon.toutiaocloud.com" {
		t.Fatalf("红果未覆盖 = %v", missing)
	}
	if missing := result.Uncovered["jichang.sgmodule"]; len(missing) != 0 {
		t.Fatalf("机场面板应全部覆盖，实际 %v", missing)
	}

	// 上游改版后应检出内容变化（内容指纹与 sha 同时变化）
	fixture["fanqie.sgmodule"] = "#!desc=V1.25：改版\n[Rule]\nDOMAIN,a.com,REJECT\nDOMAIN,lf-fe*.fqnovelstatic.com,REJECT\n"
	changed, err := Run(Options{BaseURL: options.BaseURL, Client: options.Client, ModulesDir: options.ModulesDir, BaselinePath: options.BaselinePath})
	if err != nil {
		t.Fatal(err)
	}
	// 内容变了且 #!desc 版本号也变了：两条都要报，desc 那条是给人看的版本线索
	if len(changed.Changes) != 2 {
		t.Fatalf("应检出 2 条变更（内容 + #!desc），实际 %v", changed.Changes)
	}
	if !strings.Contains(changed.Changes[0], "内容变化") {
		t.Fatalf("首条应为内容变化，实际 %q", changed.Changes[0])
	}
	if !strings.Contains(changed.Changes[1], "#!desc") || !strings.Contains(changed.Changes[1], "V1.25") {
		t.Fatalf("次条应带新旧 #!desc 版本号，实际 %q", changed.Changes[1])
	}
	if !strings.Contains(Render(changed), "V1.25") {
		t.Fatalf("issue 正文应出现新版本号")
	}
	// 把基线更新到改版后，再验证「只补注释」不会触发实质变更
	if _, err := Run(Options{BaseURL: options.BaseURL, Client: options.Client, ModulesDir: options.ModulesDir, BaselinePath: options.BaselinePath, UpdateBaseline: true}); err != nil {
		t.Fatal(err)
	}

	// 只补注释：sha 变、内容指纹不变，只进「仅格式/注释变化」，不触发 issue
	fixture["fanqie.sgmodule"] = "#!desc=V1.25：改版\n# 补充说明\n[Rule]\nDOMAIN,a.com,REJECT\nDOMAIN,lf-fe*.fqnovelstatic.com,REJECT\n"
	cosmetic, err := Run(Options{BaseURL: options.BaseURL, Client: options.Client, ModulesDir: options.ModulesDir, BaselinePath: options.BaselinePath})
	if err != nil {
		t.Fatal(err)
	}
	if len(cosmetic.Changes) != 0 || len(cosmetic.Cosmetic) != 1 {
		t.Fatalf("仅注释变化不应算实质变更，实际 changes=%v cosmetic=%v", cosmetic.Changes, cosmetic.Cosmetic)
	}

	report := Render(result)
	for _, want := range []string{"只读", "零模型调用", "不代表应补入", "不调用模型"} {
		if !strings.Contains(report, want) {
			t.Fatalf("报告缺少只读声明 %q", want)
		}
	}
}

// TestRunDiscoversAddedAndRemoved 锁住 #149 验收的关键一路：监控对象来自目录
// 列表而不是硬编码清单——上游新增模块要被采集，基线里的模块消失要报变更，
// 两者都进 Changes（即都会开 issue），而不是让 job 静默变红。
func TestRunDiscoversAddedAndRemoved(t *testing.T) {
	files := map[string]string{
		"keep.sgmodule": "#!desc=V1\n[Rule]\nDOMAIN,a.com,REJECT\n",
		"new.sgmodule":  "#!desc=V1\n[Rule]\n",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		if name == "/" || name == "." {
			entries := []map[string]string{}
			for file := range files {
				entries = append(entries, map[string]string{"name": file, "type": "file"})
			}
			_ = json.NewEncoder(w).Encode(entries)
			return
		}
		text, ok := files[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"content":  base64.StdEncoding.EncodeToString([]byte(text)),
			"encoding": "base64",
			"sha":      "sha-" + name,
		})
	}))
	defer server.Close()

	dir := t.TempDir()
	baselinePath := filepath.Join(dir, "baseline.json")
	baseline := Baseline{Modules: map[string]Snapshot{
		"keep.sgmodule": buildSnapshot(files["keep.sgmodule"], "sha-keep.sgmodule", 1),
		"gone.sgmodule": buildSnapshot("#!desc=V0\n", "sha-gone", 0),
	}}
	raw, err := json.Marshal(baseline)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(baselinePath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := Run(Options{BaseURL: server.URL + "/", Client: server.Client(), BaselinePath: baselinePath})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("不应有采集失败，实际 %v", result.Failures)
	}
	if len(result.Snapshots) != 2 {
		t.Fatalf("应采集目录里的 2 个模块，实际 %v", result.Snapshots)
	}
	if len(result.Changes) != 2 {
		t.Fatalf("应报新增与消失各 1 条，实际 %v", result.Changes)
	}
	joined := strings.Join(result.Changes, "\n")
	if !strings.Contains(joined, "new.sgmodule") || !strings.Contains(joined, "gone.sgmodule") || !strings.Contains(joined, "消失") {
		t.Fatalf("变更内容不符：%v", result.Changes)
	}
}

// TestRunListingFailure：目录列表拿不到时整次采集记失败（退出码 2 一路），
// 不能假装监控了 0 个模块还退出 0。
func TestRunListingFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	result, err := Run(Options{BaseURL: server.URL + "/", Client: server.Client(), BaselinePath: filepath.Join(t.TempDir(), "baseline.json")})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Failures) != 1 || !strings.Contains(result.Failures[0], "目录列表") {
		t.Fatalf("应报目录列表失败，实际 %v", result.Failures)
	}
	if len(result.Snapshots) != 0 {
		t.Fatalf("列表失败时不应有快照，实际 %v", result.Snapshots)
	}
}

// TestRunFileMissingButListed：目录里有、单文件取不到，才是真故障（404 进 Failures）。
// 与「目录里消失」区分开：后者走 reportRemoved 报变更，不在此列。
func TestRunFileMissingButListed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		if name == "/" || name == "." {
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "a.sgmodule", "type": "file"}})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	result, err := Run(Options{BaseURL: server.URL + "/", Client: server.Client(), BaselinePath: filepath.Join(t.TempDir(), "baseline.json")})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Failures) != 1 || !strings.Contains(result.Failures[0], "a.sgmodule：HTTP 404") {
		t.Fatalf("应报单文件 404 失败，实际 %v", result.Failures)
	}
}

func TestSelfTest(t *testing.T) {
	if err := SelfTest(); err != nil {
		t.Fatal(err)
	}
}

// TestContentFingerprintScope 锁住指纹口径：什么算「仅格式」、什么算「内容变化」。
// 改这里等于改判定，必须同步重新生成 rulesets/upstream-baseline.json 的 content 指纹。
func TestContentFingerprintScope(t *testing.T) {
	const base = "#!name=示例\n#!desc=V1\n[Rule]\nDOMAIN,ads.example.com,REJECT\n"
	cases := []struct {
		name     string
		text     string
		wantSame bool
	}{
		{"空行与行尾空白不算变化", "#!name=示例\n#!desc=V1\n\n[Rule]  \nDOMAIN,ads.example.com,REJECT\n", true},
		{"# 注释不算变化", base + "# 说明\n", true},
		{"#! 指令算变化", "#!name=示例\n#!desc=V2\n[Rule]\nDOMAIN,ads.example.com,REJECT\n", false},
		{"规则改动算变化", base + "DOMAIN-SUFFIX,tracker.example.com,REJECT\n", false},
		{"分号注释当前按变化处理（口径保守，改动需重生成基线）", base + "; 说明\n", false},
		{"缩进变化当前按变化处理（同上）", "#!name=示例\n#!desc=V1\n[Rule]\n  DOMAIN,ads.example.com,REJECT\n", false},
	}
	want := contentFingerprint(base)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := contentFingerprint(c.text) == want; got != c.wantSame {
				t.Fatalf("是否同指纹 = %v, 期望 %v", got, c.wantSame)
			}
		})
	}
}

func TestUpdateBaselinePreservesSnapshotOnFailure(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "listing", true: "file"}[partial], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if partial && r.URL.Path == "/" {
					_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "a.sgmodule", "type": "file"}})
					return
				}
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "baseline.json")
			const original = `{"modules":{"old.sgmodule":{"sha":"old","desc":"","domains":0}}}`
			if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
				t.Fatal(err)
			}
			result, err := Run(Options{BaseURL: server.URL + "/", Client: server.Client(), BaselinePath: path, UpdateBaseline: true})
			if err != nil || len(result.Failures) == 0 {
				t.Fatalf("expected collection failure: %v, %v", result.Failures, err)
			}
			if !partial && len(result.Changes) != 0 {
				t.Fatalf("目录列表失败不应误报模块消失：%v", result.Changes)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != original {
				t.Fatalf("baseline changed after failure: %s, %v", got, err)
			}
		})
	}
}

func TestRunPreservesPinnedRef(t *testing.T) {
	const ref = "bf13f9a437b5dee7131836d7bfe49708970b809e"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ref") != ref {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/contents/":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "demo.sgmodule", "type": "file"}})
		case "/contents/demo.sgmodule":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"content":  base64.StdEncoding.EncodeToString([]byte("#!desc=demo\n")),
				"encoding": "base64",
				"sha":      "demo-sha",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	result, err := Run(Options{BaseURL: server.URL + "/contents/?ref=" + ref, Client: server.Client(), BaselinePath: filepath.Join(t.TempDir(), "baseline.json")})
	if err != nil || len(result.Failures) != 0 || len(result.Snapshots) != 1 {
		t.Fatalf("pinned snapshot failed: %+v, %v", result, err)
	}
}

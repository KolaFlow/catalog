package ruleset

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectURLsDedup(t *testing.T) {
	dir := t.TempDir()
	content := "RULE-SET,https://a.example/x.conf,REJECT\nRULE-SET,https://a.example/x.conf,DIRECT\nRULE-SET,Inline,REJECT\n"
	if err := os.WriteFile(filepath.Join(dir, "p.conf"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	urls, err := CollectURLs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(urls) != 1 || urls[0] != "https://a.example/x.conf" {
		t.Fatalf("urls = %v", urls)
	}
}

func TestSummariseCountsTypes(t *testing.T) {
	text := "# comment\nDOMAIN,a.com\nDOMAIN-SUFFIX,b.com\nIP-CIDR,10.0.0.0/8\n"
	entry := Summarise(text)
	if entry.Lines != 3 {
		t.Fatalf("lines = %d", entry.Lines)
	}
	if entry.Types["DOMAIN"] != 1 || entry.Types["IP-CIDR"] != 1 {
		t.Fatalf("types = %v", entry.Types)
	}
	if len(entry.SHA256) != 64 {
		t.Fatalf("sha = %q", entry.SHA256)
	}
}

func TestNewTypes(t *testing.T) {
	fresh := newTypes(map[string]int{"DOMAIN": 1}, map[string]int{"DOMAIN": 2, "PROCESS-NAME": 1})
	if len(fresh) != 1 || fresh[0] != "PROCESS-NAME" {
		t.Fatalf("fresh = %v", fresh)
	}
}

const compareTestURL = "https://ruleset.example/ip/ai.conf"

func entry(lines int, kinds ...string) Entry {
	types := make(map[string]int, len(kinds))
	for _, kind := range kinds {
		types[kind]++
	}
	return Entry{Lines: lines, Types: types}
}

func TestCompareGrowthOnlyNotifiesByDefault(t *testing.T) {
	// 2026-11-15 的真实形状：402 → 540（+34%），默认只提示、不判失败。
	problem, note := compare(compareTestURL, entry(402, "IP-CIDR"), entry(600, "IP-CIDR"), 0.4, false)
	if problem != "" {
		t.Fatalf("problem = %q，增长默认不该失败", problem)
	}
	if note == "" {
		t.Fatal("增长超过阈值应有提示")
	}
}

func TestCompareGrowthFailsWhenAsked(t *testing.T) {
	problem, note := compare(compareTestURL, entry(402, "IP-CIDR"), entry(600, "IP-CIDR"), 0.4, true)
	if problem == "" {
		t.Fatal("开启 FailOnGrowth 后增长应判失败")
	}
	if note != "" {
		t.Fatalf("note = %q，判失败时不该再有提示", note)
	}
}

func TestCompareDeclineAlwaysFails(t *testing.T) {
	problem, note := compare(compareTestURL, entry(600, "IP-CIDR"), entry(300, "IP-CIDR"), 0.4, false)
	if problem == "" {
		t.Fatal("下跌超过阈值应判失败")
	}
	if note != "" {
		t.Fatalf("note = %q", note)
	}
}

func TestCompareWithinThresholdIsQuiet(t *testing.T) {
	problem, note := compare(compareTestURL, entry(100, "IP-CIDR"), entry(110, "IP-CIDR"), 0.4, true)
	if problem != "" || note != "" {
		t.Fatalf("problem = %q, note = %q，阈值内不该有任何判定", problem, note)
	}
}

func TestCompareNewTypeBeatsCountDrift(t *testing.T) {
	// 上游改结构时条目数往往同时变化，报「新类型」比报「涨了 34%」更指向根因。
	problem, note := compare(compareTestURL, entry(100, "IP-CIDR"), entry(200, "IP-CIDR", "PROCESS-NAME"), 0.4, false)
	if problem == "" {
		t.Fatal("出现新规则类型应判失败")
	}
	if note != "" {
		t.Fatalf("note = %q", note)
	}
}

func TestCompareEmptyBaselineSkipsDrift(t *testing.T) {
	problem, note := compare(compareTestURL, entry(0, "IP-CIDR"), entry(540, "IP-CIDR"), 0.4, true)
	if problem != "" || note != "" {
		t.Fatalf("problem = %q, note = %q，基线行数为 0 时不该按比例判定", problem, note)
	}
}

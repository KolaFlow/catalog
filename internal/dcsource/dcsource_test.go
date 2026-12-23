package dcsource

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// now 固定成一个时刻，避免「表龄」断言随真实时间漂移。
var now = time.Date(2026, 11, 13, 4, 0, 0, 0, time.UTC)

// 与真实表同形：version 1、date 为秒级时间戳、options 带 id/ip/port。
func tableJSON(date int64, endpoints ...string) string {
	return fmt.Sprintf(`{"version":1,"this_dc":1,"date":%d,"options":[%s]}`,
		date, strings.Join(endpoints, ","))
}

func ep(id int, ip string) string {
	return fmt.Sprintf(`{"id":%d,"ip":%q,"port":443,"flags":16}`, id, ip)
}

// fullEndpoints 是五个生产 DC 各带一条 IPv4 与一条 IPv6 的最小健康表。
// 用固定 1–5 而不是只放测试关心的 DC：覆盖检查默认就按 1–5 判。
func fullEndpoints() []string {
	return []string{
		ep(1, "149.154.175.60"), ep(1, "2001:b28:f23d:f001::a"),
		ep(2, "149.154.167.50"), ep(2, "2001:67c:4e8:f002::a"),
		ep(3, "149.154.175.100"), ep(3, "2001:b28:f23d:f003::a"),
		ep(4, "149.154.167.91"), ep(4, "2001:67c:4e8:f004::a"),
		ep(5, "91.108.56.108"), ep(5, "2001:b28:f23f:f005::a"),
	}
}

func fullTable(date int64, extra ...string) string {
	return tableJSON(date, append(fullEndpoints(), extra...)...)
}

func serve(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func runOne(t *testing.T, server *httptest.Server, source Source) Report {
	t.Helper()
	return runOneWith(t, server, source, nil)
}

func runOneWith(t *testing.T, server *httptest.Server, source Source, repo []byte) Report {
	t.Helper()
	return runOneFull(t, server, source, repo, nil)
}

func runOneFull(t *testing.T, server *httptest.Server, source Source, repo, baseline []byte) Report {
	t.Helper()
	source.URL = server.URL
	result := Run(Options{Sources: []Source{source}, Now: now, RepoTable: repo, Baseline: baseline})
	if len(result.Reports) != 1 {
		t.Fatalf("应检查 1 个源，得到 %d", len(result.Reports))
	}
	return result.Reports[0]
}

func TestHealthyTablePasses(t *testing.T) {
	fresh := now.Add(-2 * time.Hour).Unix()
	report := runOne(t, serve(t, 200, fullTable(fresh)), Source{Name: "自建 Gist", MaxAge: 72 * time.Hour})

	if len(report.Problems) != 0 {
		t.Fatalf("健康的表不该报问题，得到 %v", report.Problems)
	}
	if report.Endpoints != 10 || report.IPv4 != 5 || report.IPv6 != 5 {
		t.Fatalf("端点统计不对：%+v", report)
	}
	if got := DCList(report.DCs); got != "DC 1–5" {
		t.Fatalf("DC 列表应为 DC 1–5，得到 %s", got)
	}
	if len(report.MissingDC) != 0 {
		t.Fatalf("五个 DC 都在，不该报缺失，得到 %v", report.MissingDC)
	}
	if len(report.MissingV4) != 0 {
		t.Fatalf("每个 DC 都有 IPv4，不该报缺失，得到 %v", report.MissingV4)
	}
}

func TestRejectsWrongVersionAndEmptyOptions(t *testing.T) {
	wrong := runOne(t, serve(t, 200, `{"version":2,"date":0,"options":[{"id":1,"ip":"1.2.3.4","port":443}]}`), Source{Name: "x"})
	if len(wrong.Problems) != 1 || !strings.Contains(wrong.Problems[0], "version 应为 1") {
		t.Fatalf("version 不是 1 应报错，得到 %v", wrong.Problems)
	}

	missing := runOne(t, serve(t, 200, `{"date":0,"options":[{"id":1,"ip":"1.2.3.4","port":443}]}`), Source{Name: "x"})
	if len(missing.Problems) != 1 || !strings.Contains(missing.Problems[0], "缺失") {
		t.Fatalf("缺 version 应报错，得到 %v", missing.Problems)
	}

	empty := runOne(t, serve(t, 200, tableJSON(now.Unix())), Source{Name: "x"})
	if len(empty.Problems) != 1 || !strings.Contains(empty.Problems[0], "没有任何可用端点") {
		t.Fatalf("空 options 应报错，得到 %v", empty.Problems)
	}
}

func TestRejectsInvalidEndpoints(t *testing.T) {
	body := fullTable(now.Unix(),
		`{"id":0,"ip":"1.2.3.4","port":443}`,
		`{"id":1,"ip":"not-an-ip","port":443}`,
		`{"id":2,"ip":"1.2.3.4","port":70000}`,
	)
	report := runOne(t, serve(t, 200, body), Source{Name: "x"})
	if report.Endpoints != 10 {
		t.Fatalf("只应有 10 条合格端点，得到 %d", report.Endpoints)
	}
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "3 条端点缺少合法") {
		t.Fatalf("应报 3 条非法端点，得到 %v", report.Problems)
	}
}

func TestReportsDCWithoutIPv4(t *testing.T) {
	body := tableJSON(now.Unix(),
		ep(1, "149.154.175.60"), ep(1, "2001:b28:f23d:f001::a"),
		ep(2, "2001:67c:4e8:f002::a"),
		ep(3, "149.154.175.100"), ep(3, "2001:b28:f23d:f003::a"),
		ep(4, "149.154.167.91"), ep(4, "2001:67c:4e8:f004::a"),
		ep(5, "91.108.56.108"), ep(5, "2001:b28:f23f:f005::a"),
	)
	report := runOne(t, serve(t, 200, body), Source{Name: "x"})
	if len(report.MissingDC) != 0 {
		t.Fatalf("五个 DC 都在，不该报整段缺失，得到 %v", report.MissingDC)
	}
	if len(report.MissingV4) != 1 || report.MissingV4[0] != 2 {
		t.Fatalf("DC 2 只有 IPv6，应报缺 IPv4，得到 %v", report.MissingV4)
	}
	if !strings.Contains(report.Problems[0], "DC 2 没有 IPv4") {
		t.Fatalf("问题文案应点名 DC 2，得到 %v", report.Problems)
	}
}

func TestReportsEntireDCMissing(t *testing.T) {
	// 表里 DC 1–4 两族齐全、DC 5 整段没有：旧口径只看「已出现 DC 的 IPv4」，
	// missingV4 为空，面板与周检都会误报绿。
	body := tableJSON(now.Unix(),
		ep(1, "149.154.175.60"), ep(1, "2001:b28:f23d:f001::a"),
		ep(2, "149.154.167.50"), ep(2, "2001:67c:4e8:f002::a"),
		ep(3, "149.154.175.100"), ep(3, "2001:b28:f23d:f003::a"),
		ep(4, "149.154.167.91"), ep(4, "2001:67c:4e8:f004::a"),
	)
	report := runOne(t, serve(t, 200, body), Source{Name: "x"})
	if len(report.MissingDC) != 1 || report.MissingDC[0] != 5 {
		t.Fatalf("DC 5 整段缺失应被点名，得到 %v", report.MissingDC)
	}
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "DC 5 完全缺失") {
		t.Fatalf("应报 DC 5 完全缺失，得到 %v", report.Problems)
	}
}

func TestReportsNoIPv6(t *testing.T) {
	body := tableJSON(now.Unix(),
		ep(1, "149.154.175.60"), ep(2, "149.154.167.50"), ep(3, "149.154.175.100"),
		ep(4, "149.154.167.91"), ep(5, "91.108.56.108"),
	)
	report := runOne(t, serve(t, 200, body), Source{Name: "x"})
	if report.IPv6 != 0 {
		t.Fatalf("这张表没有 IPv6 端点，统计应为 0，得到 %d", report.IPv6)
	}
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "没有任何 IPv6 端点") {
		t.Fatalf("默认 IPV6=true，缺整个 IPv6 应报错，得到 %v", report.Problems)
	}
}

func TestCrossCheckRepoTableMatchesGist(t *testing.T) {
	body := fullTable(now.Unix())
	// 字段顺序不同、空白不同都算同一份发布：比较的是 date + 端点集合。
	reordered := tableJSON(now.Unix(), reverse(fullEndpoints())...)
	report := runOneWith(t, serve(t, 200, body), Source{Name: "自建 Gist", CheckRepo: true}, []byte(reordered))
	if len(report.Problems) != 0 {
		t.Fatalf("端点集合相同不该报不一致，得到 %v", report.Problems)
	}
	if !report.RepoChecked || !strings.Contains(summarise(report), "已核对仓库 dc/") {
		t.Fatalf("报告应标明做过仓库交叉核对，得到 %q", summarise(report))
	}
}

func TestCrossCheckRepoTableMismatch(t *testing.T) {
	remote := fullTable(now.Unix())
	local := tableJSON(now.Unix(), fullEndpoints()[:len(fullEndpoints())-1]...)
	report := runOneWith(t, serve(t, 200, remote), Source{Name: "自建 Gist", CheckRepo: true}, []byte(local))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "与仓库 dc/ 不一致") {
		t.Fatalf("少一条端点应报发布不一致，得到 %v", report.Problems)
	}
	if !strings.Contains(report.Problems[0], "Gist 少 0 条 / 多 1 条") {
		t.Fatalf("应点名差异条数，得到 %v", report.Problems)
	}
}

func TestCrossCheckRepoTableDateMismatch(t *testing.T) {
	body := fullTable(now.Unix())
	local := fullTable(now.Unix() - 3600)
	report := runOneWith(t, serve(t, 200, body), Source{Name: "自建 Gist", CheckRepo: true}, []byte(local))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "date 不同") {
		t.Fatalf("date 不同应报发布不一致，得到 %v", report.Problems)
	}
}

func TestCrossCheckRepoTableInvalid(t *testing.T) {
	report := runOneWith(t, serve(t, 200, fullTable(now.Unix())), Source{Name: "自建 Gist", CheckRepo: true}, []byte(`{"version":1`))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "仓库 dc/ 表不可用") {
		t.Fatalf("仓库表坏了应报清楚，得到 %v", report.Problems)
	}
}

func TestCrossCheckSkipsInvalidRemote(t *testing.T) {
	// 远端 JSON 坏了由 analyse 报，交叉核对不要重复报同一个问题。
	report := runOneWith(t, serve(t, 200, "<html>502</html>"), Source{Name: "自建 Gist", CheckRepo: true}, []byte(fullTable(now.Unix())))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "不是合法 JSON") {
		t.Fatalf("只应报一次远端格式错误，得到 %v", report.Problems)
	}
}

func TestBaselineLossUnderThreshold(t *testing.T) {
	baseline := fullTable(now.Unix() - 7*24*3600)
	current := tableJSON(now.Unix(), fullEndpoints()[:len(fullEndpoints())-1]...)
	report := runOneFull(t, serve(t, 200, current), Source{Name: "自建 Gist", CheckRepo: true}, nil, []byte(baseline))
	if len(report.Problems) != 0 {
		t.Fatalf("丢失 1/10 不该报错，得到 %v", report.Problems)
	}
	if !report.BaselineChecked || report.BaselineLost != 1 || report.BaselineAdded != 0 {
		t.Fatalf("基线统计不对：checked=%v lost=%d added=%d", report.BaselineChecked, report.BaselineLost, report.BaselineAdded)
	}
	if !strings.Contains(summarise(report), "较 7 天前 -1/+0") {
		t.Fatalf("报告应展示基线差，得到 %q", summarise(report))
	}
}

func TestBaselineLossOverThreshold(t *testing.T) {
	baseline := fullTable(now.Unix() - 7*24*3600)
	current := tableJSON(now.Unix(),
		ep(1, "149.154.175.60"), ep(1, "2001:b28:f23d:f001::a"),
		ep(2, "149.154.167.50"), ep(3, "149.154.175.100"),
		ep(4, "149.154.167.91"), ep(5, "91.108.56.108"),
	)
	report := runOneFull(t, serve(t, 200, current), Source{Name: "自建 Gist", CheckRepo: true}, nil, []byte(baseline))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "丢失 4/10 条（40%）") {
		t.Fatalf("丢失 40%% 应报错，得到 %v", report.Problems)
	}
}

func TestBaselineAddedOnlyIsHealthy(t *testing.T) {
	baseline := tableJSON(now.Unix()-7*24*3600, fullEndpoints()[:8]...)
	current := fullTable(now.Unix())
	report := runOneFull(t, serve(t, 200, current), Source{Name: "自建 Gist", CheckRepo: true}, nil, []byte(baseline))
	if len(report.Problems) != 0 {
		t.Fatalf("只新增端点不该报错，得到 %v", report.Problems)
	}
	if report.BaselineLost != 0 || report.BaselineAdded != 2 {
		t.Fatalf("基线统计不对：lost=%d added=%d", report.BaselineLost, report.BaselineAdded)
	}
}

func TestBaselineInvalid(t *testing.T) {
	report := runOneFull(t, serve(t, 200, fullTable(now.Unix())), Source{Name: "自建 Gist", CheckRepo: true}, nil, []byte(`{"version":1`))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "基线表不可用") {
		t.Fatalf("基线坏了应报清楚，得到 %v", report.Problems)
	}
	if report.BaselineChecked {
		t.Fatal("基线不可用时不应标记已检查")
	}
}

func TestBaselineSkipsInvalidCurrent(t *testing.T) {
	report := runOneFull(t, serve(t, 200, "<html>502</html>"), Source{Name: "自建 Gist", CheckRepo: true}, nil, []byte(fullTable(now.Unix())))
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "不是合法 JSON") {
		t.Fatalf("当前表坏了只应由 analyse 报一次，得到 %v", report.Problems)
	}
	if report.BaselineChecked {
		t.Fatal("当前表不可用时不应标记基线已检查")
	}
}

func reverse(items []string) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[len(items)-1-i] = item
	}
	return out
}

func TestFreshnessOnlyWhenMaxAgeSet(t *testing.T) {
	old := now.Add(-5 * 24 * time.Hour).Unix()
	body := fullTable(old)

	stale := runOne(t, serve(t, 200, body), Source{Name: "自建 Gist", MaxAge: 72 * time.Hour})
	if len(stale.Problems) != 1 || !strings.Contains(stale.Problems[0], "未更新") {
		t.Fatalf("超过 MaxAge 应报停更，得到 %v", stale.Problems)
	}

	// 官方源与 Sukka 的更新节奏不由本仓控制，不设 MaxAge 就不该因表龄报错
	lenient := runOne(t, serve(t, 200, body), Source{Name: "Surge 官方"})
	if len(lenient.Problems) != 0 {
		t.Fatalf("不设 MaxAge 时不该因表龄报错，得到 %v", lenient.Problems)
	}
}

func TestMissingDateIsProblemOnlyWhenFreshnessChecked(t *testing.T) {
	body := tableJSON(0, fullEndpoints()...)
	checked := runOne(t, serve(t, 200, body), Source{Name: "自建 Gist", MaxAge: 72 * time.Hour})
	if len(checked.Problems) != 1 || !strings.Contains(checked.Problems[0], "没有 date") {
		t.Fatalf("查新鲜度时缺 date 应报错，得到 %v", checked.Problems)
	}
	if !checked.Date.IsZero() {
		t.Fatalf("缺 date 时不应填出时间，得到 %v", checked.Date)
	}
}

func TestToleratedStatusBecomesNote(t *testing.T) {
	source := Source{Name: "Sukka", Tolerate: map[int]string{http.StatusForbidden: "对数据中心 IP 返 403"}}
	report := runOne(t, serve(t, 403, "forbidden"), source)
	if len(report.Problems) != 0 {
		t.Fatalf("已知限制不该算失败，得到 %v", report.Problems)
	}
	if len(report.Notes) != 1 || !strings.Contains(report.Notes[0], "403") {
		t.Fatalf("应记一条提示，得到 %v", report.Notes)
	}
}

func TestOtherStatusIsProblem(t *testing.T) {
	report := runOne(t, serve(t, 404, "not found"), Source{Name: "自建 Gist"})
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "HTTP 404") {
		t.Fatalf("404 应算失败，得到 %v", report.Problems)
	}
}

func TestOversizedResponseRejected(t *testing.T) {
	body := `{"version":1,"date":1,"options":[{"id":1,"ip":"1.2.3.4","port":443}],"pad":"` +
		strings.Repeat("x", maxBytes) + `"}`
	report := runOne(t, serve(t, 200, body), Source{Name: "x"})
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "256 KiB") {
		t.Fatalf("超过 256 KiB 应报错，得到 %v", report.Problems)
	}
}

func TestInvalidJSONRejected(t *testing.T) {
	report := runOne(t, serve(t, 200, "<html>502 Bad Gateway</html>"), Source{Name: "x"})
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "不是合法 JSON") {
		t.Fatalf("非 JSON 应报错，得到 %v", report.Problems)
	}
}

func TestRenderListsProblemsAndNotes(t *testing.T) {
	result := Result{Reports: []Report{
		{Name: "自建 Gist", Status: 200, Endpoints: 21, IPv4: 14, IPv6: 7, DCs: []int{1, 2, 3, 4, 5}, Date: now.Add(-time.Hour), Age: time.Hour},
		{Name: "Sukka", Status: 403, Notes: []string{"Sukka：HTTP 403（对数据中心 IP 返 403）"}},
	}}
	text := result.Render()
	if !strings.Contains(text, "21 端点（v4 14 / v6 7）") || !strings.Contains(text, "DC 1–5") {
		t.Fatalf("报告应含端点统计与 DC 区间：\n%s", text)
	}
	if !strings.Contains(text, "[失败项]\n  （无）") {
		t.Fatalf("没有失败时应写（无）：\n%s", text)
	}
	if !strings.Contains(text, "提示项") || !strings.Contains(text, "403") {
		t.Fatalf("提示项应出现：\n%s", text)
	}
}

func TestDCListCompactsOnlyContiguous(t *testing.T) {
	cases := []struct {
		in   []int
		want string
	}{
		{[]int{1, 2, 3, 4, 5}, "DC 1–5"},
		{[]int{1}, "DC 1"},
		{[]int{1, 2, 4}, "DC 1、2、4"},
		{nil, "无 DC"},
	}
	for _, item := range cases {
		if got := DCList(item.in); got != item.want {
			t.Fatalf("DCList(%v) = %s，应为 %s", item.in, got, item.want)
		}
	}
}

func TestVerifyBytes(t *testing.T) {
	local := fullTable(now.Unix())
	if err := VerifyBytes([]byte(local), []byte(fullTable(now.Unix()))); err != nil {
		t.Fatalf("同一份表应一致：%v", err)
	}
	if err := VerifyBytes([]byte(local), []byte(fullTable(now.Unix()-3600))); err == nil || !strings.Contains(err.Error(), "date 不同") {
		t.Fatalf("date 不同应报差异，得到 %v", err)
	}
	if err := VerifyBytes([]byte(fullTable(now.Unix())), []byte(tableJSON(now.Unix(), fullEndpoints()[:len(fullEndpoints())-1]...))); err == nil || !strings.Contains(err.Error(), "Gist 少 1 条 / 多 0 条") {
		t.Fatalf("端点不同应报差异，得到 %v", err)
	}
	if err := VerifyBytes([]byte(local), []byte(`{"version":1`)); err == nil || !strings.Contains(err.Error(), "对照表不可用") {
		t.Fatalf("对照表坏了应报错，得到 %v", err)
	}
}

func TestVerifyURL(t *testing.T) {
	body := fullTable(now.Unix())
	ok := serve(t, 200, body)
	if err := VerifyURL(nil, []byte(body), ok.URL); err != nil {
		t.Fatalf("一致的远端应通过：%v", err)
	}
	bad := serve(t, 404, "not found")
	if err := VerifyURL(nil, []byte(body), bad.URL); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("HTTP 404 应报错，得到 %v", err)
	}
	broken := serve(t, 200, `{"version":1`)
	if err := VerifyURL(nil, []byte(body), broken.URL); err == nil || !strings.Contains(err.Error(), "对照表不可用") {
		t.Fatalf("远端坏 JSON 应报错，得到 %v", err)
	}
}

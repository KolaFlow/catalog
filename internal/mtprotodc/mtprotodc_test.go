package mtprotodc

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCanonicalIP(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"2001:0b28:f23d:f001:0000:0000:0000:000a": "2001:b28:f23d:f001::a",
		"2001:b28:f23d:f001::a":                   "2001:b28:f23d:f001::a",
		"2001:067c:04e8:f002:0000:0000:0000:000a": "2001:67c:4e8:f002::a",
		"149.154.175.51":                          "149.154.175.51",
		"dc.example.com":                          "dc.example.com", // 解析失败原样返回
		"":                                        "",
	}
	for in, want := range cases {
		if got := CanonicalIP(in); got != want {
			t.Errorf("CanonicalIP(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// fixture 造一张够格发布的表：5 个 DC，各 2 个 IPv4 + 1 个 IPv6。
func fixture() Config {
	cfg := Config{Date: 1794501239, Expires: 1794505246, ThisDC: 1, Version: 1}
	for dc := range 5 {
		id := dc + 1
		cfg.Options = append(cfg.Options,
			Option{Flags: FlagStatic, ID: id, IP: "149.154.175." + string(rune('0'+id)), Port: 443},
			Option{Flags: 0, ID: id, IP: "149.154.167." + string(rune('0'+id)), Port: 443},
			Option{Flags: FlagIPv6, ID: id, IP: "2001:0b28:f23d:f00" + string(rune('0'+id)) + ":0000:0000:0000:000a", Port: 443},
		)
	}
	return cfg
}

func TestNormalizeFoldsIPv6Spellings(t *testing.T) {
	t.Parallel()

	cfg := Config{Options: []Option{
		{Flags: FlagIPv6, ID: 1, IP: "2001:0b28:f23d:f001:0000:0000:0000:000a", Port: 443},
		{Flags: FlagIPv6 | FlagStatic, ID: 1, IP: "2001:b28:f23d:f001::a", Port: 443},
	}}

	got, stats := Normalize(cfg)

	if len(got.Options) != 1 {
		t.Fatalf("折叠后应剩 1 条，实际 %d 条：%+v", len(got.Options), got.Options)
	}
	if got.Options[0].IP != "2001:b28:f23d:f001::a" {
		t.Errorf("地址未归一：%q", got.Options[0].IP)
	}
	if got.Options[0].Flags != FlagIPv6|FlagStatic {
		t.Errorf("flags 未按位或：%d", got.Options[0].Flags)
	}
	if stats.Rewritten != 1 || stats.Collapsed() != 1 {
		t.Errorf("统计不对：%+v", stats)
	}
}

func TestNormalizeFoldsIPv4FlagVariants(t *testing.T) {
	t.Parallel()

	// 备份列表和 live 列表各给了一条，地址相同、只有 STATIC 位不同。
	cfg := Config{Options: []Option{
		{Flags: 0, ID: 2, IP: "149.154.167.41", Port: 443},
		{Flags: FlagStatic, ID: 2, IP: "149.154.167.41", Port: 443},
	}}

	got, _ := Normalize(cfg)

	if len(got.Options) != 1 {
		t.Fatalf("应折叠成 1 条，实际 %d 条", len(got.Options))
	}
	if got.Options[0].Flags != FlagStatic {
		t.Errorf("flags 应为 %d，实际 %d", FlagStatic, got.Options[0].Flags)
	}
}

func TestNormalizeKeepsFunctionalAndSecretVariants(t *testing.T) {
	t.Parallel()

	cfg := Config{Options: []Option{
		{Flags: FlagIPv6, ID: 2, IP: "2001:67c:4e8:f002::a", Port: 443},
		{Flags: FlagIPv6 | FlagMedia, ID: 2, IP: "2001:67c:4e8:f002::a", Port: 443},
		{Flags: FlagIPv6 | FlagSecret, ID: 2, IP: "2001:67c:4e8:f002::a", Port: 443, Secret: "not-a-real-secret"},
	}}

	got, _ := Normalize(cfg)

	if len(got.Options) != 3 {
		t.Fatalf("功能位或 secret 不同的端点不该合并，实际剩 %d 条", len(got.Options))
	}
}

func TestNormalizeIsIdempotent(t *testing.T) {
	t.Parallel()

	once, _ := Normalize(fixture())
	twice, stats := Normalize(once)

	if stats.Collapsed() != 0 || stats.Rewritten != 0 {
		t.Errorf("第二次规整不该再有变化：%+v", stats)
	}
	if len(twice.Options) != len(once.Options) {
		t.Errorf("条数变了：%d → %d", len(once.Options), len(twice.Options))
	}
	for i := range once.Options {
		if once.Options[i] != twice.Options[i] {
			t.Errorf("第 %d 条不一致：%+v vs %+v", i, once.Options[i], twice.Options[i])
		}
	}
}

func TestNormalizeKeepsEveryEndpoint(t *testing.T) {
	t.Parallel()

	original := fixture()
	normalized, _ := Normalize(original)

	before := Endpoints(original)
	after := Endpoints(normalized)
	if len(before) != len(after) {
		t.Fatalf("端点集合大小变了：%d → %d", len(before), len(after))
	}
	for key := range before {
		if _, ok := after[key]; !ok {
			t.Errorf("端点丢失：%s", key)
		}
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	t.Run("正常表通过", func(t *testing.T) {
		t.Parallel()
		report, err := Validate(fixture())
		if err != nil {
			t.Fatalf("不该失败：%v", err)
		}
		if report.IPv4 != 10 || report.IPv6 != 5 {
			t.Errorf("统计不对：%+v", report)
		}
		if !slices.Equal(report.Ports, []int{443}) {
			t.Errorf("端口不对：%v", report.Ports)
		}
	})

	t.Run("空表", func(t *testing.T) {
		t.Parallel()
		if _, err := Validate(Config{}); err == nil {
			t.Fatal("空表应报错")
		}
	})

	t.Run("重复端点", func(t *testing.T) {
		t.Parallel()
		cfg := fixture()
		cfg.Options = append(cfg.Options, cfg.Options[0])
		if _, err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "重复") {
			t.Fatalf("应报重复端点，实际：%v", err)
		}
	})

	t.Run("条数不够", func(t *testing.T) {
		t.Parallel()
		cfg := fixture()
		cfg.Options = cfg.Options[:5]
		if _, err := Validate(cfg); err == nil {
			t.Fatal("条数不够应报错")
		}
	})

	t.Run("某个 DC 缺 IPv4", func(t *testing.T) {
		t.Parallel()
		cfg := fixture()
		kept := cfg.Options[:0]
		for _, option := range cfg.Options {
			if option.ID == 3 && !strings.Contains(option.IP, ":") {
				continue
			}
			kept = append(kept, option)
		}
		cfg.Options = kept
		// 补两条 IPv6 把总数拉回门槛之上，确保失败原因是「缺 IPv4」而不是条数
		cfg.Options = append(cfg.Options,
			Option{Flags: FlagIPv6, ID: 3, IP: "2001:0b28:f23d:f003::b", Port: 443},
			Option{Flags: FlagIPv6, ID: 3, IP: "2001:0b28:f23d:f003::c", Port: 443},
		)
		if _, err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "DC3") {
			t.Fatalf("应报 DC3 缺 IPv4，实际：%v", err)
		}
	})

	t.Run("地址不合法", func(t *testing.T) {
		t.Parallel()
		cfg := fixture()
		cfg.Options[0].IP = "not-an-ip"
		if _, err := Validate(cfg); err == nil {
			t.Fatal("非法地址应报错")
		}
	})
}

func TestRunRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	in := filepath.Join(dir, "raw.json")
	out := filepath.Join(dir, "normalized.json")

	raw := fixture()
	raw.Options = append(raw.Options,
		Option{Flags: FlagIPv6, ID: 1, IP: "2001:b28:f23d:f001::a", Port: 443}, // 与展开写法重复
	)
	if err := Save(in, raw); err != nil {
		t.Fatalf("写夹具失败：%v", err)
	}

	var stdout bytes.Buffer
	if err := Run([]string{"--in", in, "--out", out}, &stdout); err != nil {
		t.Fatalf("规整失败：%v", err)
	}
	if !strings.Contains(stdout.String(), "折叠 1") {
		t.Errorf("摘要没提到折叠数：%s", stdout.String())
	}

	written, err := Load(out)
	if err != nil {
		t.Fatalf("读回失败：%v", err)
	}
	if len(written.Options) != len(raw.Options)-1 {
		t.Errorf("写出的条数不对：%d", len(written.Options))
	}

	// 再跑一遍应完全不变
	var second bytes.Buffer
	if err := Run([]string{"--in", out, "--out", out}, &second); err != nil {
		t.Fatalf("第二次规整失败：%v", err)
	}
	again, err := Load(out)
	if err != nil {
		t.Fatalf("读回失败：%v", err)
	}
	if len(again.Options) != len(written.Options) {
		t.Errorf("幂等性被破坏：%d → %d", len(written.Options), len(again.Options))
	}

	// --check 走只读分支
	var checkOut bytes.Buffer
	if err := Run([]string{"--check", out}, &checkOut); err != nil {
		t.Fatalf("体检失败：%v", err)
	}
	if !strings.Contains(checkOut.String(), "端点 **") {
		t.Errorf("体检摘要格式不对：%s", checkOut.String())
	}
}

func TestRunRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("不是 JSON"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	if err := Run([]string{"--in", bad}, &stdout); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if err := Run(nil, &stdout); err == nil {
		t.Fatal("缺参数应报错")
	}
}

// 同一个 (DC, 地址, 端口) 出现两个不同 secret 时，折叠键不同、折叠不掉，但端点集合会少
// 一个——这种表发出去等于对同一端点给了两个密钥。两层防线都必须拦住它：规整后的端点损失
// 检查（写出前）与 Validate 的重复端点检查（体检）。退出码也要是 2，让定时任务知道是数据坏了。
func TestRunRefusesDuplicateEndpoint(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	in := filepath.Join(dir, "raw.json")
	out := filepath.Join(dir, "normalized.json")

	raw := fixture()
	raw.Options = append(raw.Options,
		Option{Flags: FlagSecret, ID: 1, IP: "149.154.175.1", Port: 443, Secret: "another-placeholder"},
	)
	if err := Save(in, raw); err != nil {
		t.Fatalf("写夹具失败：%v", err)
	}

	err := Run([]string{"--in", in, "--out", out}, &bytes.Buffer{})
	if _, ok := errors.AsType[RejectError](err); !ok {
		t.Fatalf("应返回 RejectError（退出码 2），实际：%v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Error("拒绝写出时不应该创建输出文件")
	}
}

// 漂移护栏按比例算：基线 20 条时，丢 5 条在 30% 阈值内放行，20% 阈值下就该拒绝。
func TestRunDriftGuard(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	baselinePath := filepath.Join(dir, "baseline.json")
	in := filepath.Join(dir, "raw.json")
	out := filepath.Join(dir, "normalized.json")

	// 基线：fixture（15 条）+ 每个 DC 再补一条 IPv4 = 20 条
	baseline := fixture()
	for dc := range 5 {
		id := dc + 1
		baseline.Options = append(baseline.Options,
			Option{Flags: 0, ID: id, IP: "91.108.56." + string(rune('0'+id)), Port: 443})
	}
	if err := Save(baselinePath, baseline); err != nil {
		t.Fatalf("写基线失败：%v", err)
	}

	// 本版只有 fixture 的 15 条 → 丢 5 条
	if err := Save(in, fixture()); err != nil {
		t.Fatalf("写夹具失败：%v", err)
	}

	// 30%（默认）容忍 6 条，放行并写出
	var stdout bytes.Buffer
	if err := Run([]string{"--in", in, "--out", out, "--baseline", baselinePath}, &stdout); err != nil {
		t.Fatalf("阈值内不该拒绝：%v", err)
	}
	if !strings.Contains(stdout.String(), "丢失 5（容忍上限 6）") {
		t.Errorf("摘要没报漂移：%s", stdout.String())
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("阈值内应正常写出：%v", err)
	}

	// 20% 只容忍 4 条，必须拒绝且不写文件
	out2 := filepath.Join(dir, "normalized2.json")
	err := Run([]string{"--in", in, "--out", out2, "--baseline", baselinePath, "--max-loss", "0.2"}, &bytes.Buffer{})
	if _, ok := errors.AsType[RejectError](err); !ok {
		t.Fatalf("超阈值应返回 RejectError，实际：%v", err)
	}
	if _, statErr := os.Stat(out2); !os.IsNotExist(statErr) {
		t.Error("拒绝写出时不应该创建输出文件")
	}
}

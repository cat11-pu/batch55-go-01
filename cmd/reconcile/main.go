package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	scale "gsb/batch55-go-game-03"
)

type checker struct {
	failures []string
}

func (c *checker) expect(cond bool, format string, args ...any) {
	if !cond {
		c.failures = append(c.failures, fmt.Sprintf(format, args...))
	}
}

func standardConfig() scale.EncounterConfig {
	return scale.EncounterConfig{
		Tiers: []scale.ScaleTier{
			{PartySize: 1, HealthPermille: 1000, DamagePermille: 1000},
			{PartySize: 3, HealthPermille: 1500, DamagePermille: 1200},
			{PartySize: 5, HealthPermille: 1800, DamagePermille: 1400},
			{PartySize: 8, HealthPermille: 2000, DamagePermille: 1500},
		},
		Drops: []scale.DropEntry{
			{ItemID: "relic", Quantity: 1, Quality: 3},
			{ItemID: "core", Quantity: 1, Quality: 2},
		},
		RewardQuality: 3,
	}
}

func newTable(c *checker, cfg scale.EncounterConfig) *scale.ScaleTable {
	table, err := scale.NewScaleTable(cfg)
	c.expect(err == nil, "NewScaleTable: unexpected error %v", err)
	return table
}

func findRepoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.Contains(string(data), "module gsb/batch55-go-game-03") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}

func runGoTool(root string, args ...string) string {
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	text := strings.TrimRight(string(out), "\n")
	if text == "" {
		text = "(no output; command succeeded)"
	}
	if err != nil {
		text += "\n[command failed] " + err.Error()
	}
	return text
}

func main() {
	c := &checker{}
	cfg := standardConfig()
	var b strings.Builder
	w := func(format string, args ...any) {
		fmt.Fprintf(&b, format+"\n", args...)
	}

	w("# 弹性副本档位换算对账（batch55-go-game-03）")
	w("")
	w("本报告由 `cmd/reconcile` 调用 `task.ScaleTable` 公开 API 实跑生成，")
	w("所有数字均为整数千分比换算（先乘后整除向下取整、下限 1）的真实输出；")
	w("工具内置不变量断言，任一断言失败会以非零状态退出。")
	w("")
	w("## 0. 配置基线")
	w("")
	w("| 档位（人数阈值） | 生命倍率（千分比） | 伤害倍率（千分比） |")
	w("| ---: | ---: | ---: |")
	for _, tier := range cfg.Tiers {
		w("| %d 人档 | %d‰（%.1f×） | %d‰（%.1f×） |",
			tier.PartySize, tier.HealthPermille, float64(tier.HealthPermille)/1000,
			tier.DamagePermille, float64(tier.DamagePermille)/1000)
	}
	w("")
	w("掉落配置（静态，不随档位变化）：")
	w("")
	w("| 物品编号 | 数量 | 品质 | 奖励品质 |")
	w("| --- | ---: | ---: | ---: |")
	for _, drop := range cfg.Drops {
		w("| `%s` | %d | %d | %d |", drop.ItemID, drop.Quantity, drop.Quality, cfg.RewardQuality)
	}
	w("")

	// 对账一：三人档 vs 五人档，同一组基础属性。
	w("## 1. 三人档与五人档换算对照")
	w("")
	w("同一组基础属性 `baseHealth=100, baseDamage=100`（与验收测试一致），")
	w("分别在锁定 3 人档与 5 人档的表上换算：")
	w("")
	w("| 档位 | 生命倍率 | 伤害倍率 | 基础生命 | 换算生命（整除向下取整） | 基础伤害 | 换算伤害 |")
	w("| --- | ---: | ---: | ---: | ---: | ---: | ---: |")

	t3 := newTable(c, cfg)
	p3, err := t3.Lock(3, 100, 100)
	c.expect(err == nil, "lock 3: %v", err)
	t5 := newTable(c, cfg)
	p5, err := t5.Lock(5, 100, 100)
	c.expect(err == nil, "lock 5: %v", err)

	h3, err := t3.ScaleHealth(100)
	c.expect(err == nil && h3 == 150, "3档 ScaleHealth(100)=%d err=%v", h3, err)
	d3, err := t3.ScaleDamage(100)
	c.expect(err == nil && d3 == 120, "3档 ScaleDamage(100)=%d err=%v", d3, err)
	h5, err := t5.ScaleHealth(100)
	c.expect(err == nil && h5 == 180, "5档 ScaleHealth(100)=%d err=%v", h5, err)
	d5, err := t5.ScaleDamage(100)
	c.expect(err == nil && d5 == 140, "5档 ScaleDamage(100)=%d err=%v", d5, err)
	c.expect(p3.MaxHealth == 150 && p3.MaxDamage == 120, "3档 profile=%+v", p3)
	c.expect(p5.MaxHealth == 180 && p5.MaxDamage == 140, "5档 profile=%+v", p5)

	w("| 3 人档（阈值 3） | %d‰ | %d‰ | 100 | **%d** | 100 | **%d** |",
		p3.HealthPermille, p3.DamagePermille, p3.MaxHealth, p3.MaxDamage)
	w("| 5 人档（阈值 5） | %d‰ | %d‰ | 100 | **%d** | 100 | **%d** |",
		p5.HealthPermille, p5.DamagePermille, p5.MaxHealth, p5.MaxDamage)
	w("")
	w("差值：5 人档相对 3 人档生命 +%d（%d→%d）、伤害 +%d（%d→%d）。",
		p5.MaxHealth-p3.MaxHealth, p3.MaxHealth, p5.MaxHealth,
		p5.MaxDamage-p3.MaxDamage, p3.MaxDamage, p5.MaxDamage)
	w("")

	w("为验证“不出现小数点后的半血”，再取一组会产生小数乘积的基础值")
	w("`baseHealth=333, baseDamage=77`，对照浮点直算与整数千分比取整：")
	w("")
	w("| 档位 | 项目 | 浮点直算（旧缺陷） | 整数乘法→整除向下取整（现实现） |")
	w("| --- | --- | ---: | ---: |")

	h333_3, err := t3.ScaleHealth(333)
	c.expect(err == nil && h333_3 == 499, "3档 ScaleHealth(333)=%d", h333_3)
	h333_5, err := t5.ScaleHealth(333)
	c.expect(err == nil && h333_5 == 599, "5档 ScaleHealth(333)=%d", h333_5)
	d77_3, err := t3.ScaleDamage(77)
	c.expect(err == nil && d77_3 == 92, "3档 ScaleDamage(77)=%d", d77_3)
	d77_5, err := t5.ScaleDamage(77)
	c.expect(err == nil && d77_5 == 107, "5档 ScaleDamage(77)=%d", d77_5)

	w("| 3 人档 | 生命 333×1500‰ | 499.5（血条出现 0.5） | `333×1500/1000 = 499500/1000 = `**%d** |", h333_3)
	w("| 5 人档 | 生命 333×1800‰ | 599.4 | `333×1800/1000 = 599400/1000 = `**%d** |", h333_5)
	w("| 3 人档 | 伤害 77×1200‰ | 92.4 | `77×1200/1000 = 92400/1000 = `**%d** |", d77_3)
	w("| 5 人档 | 伤害 77×1400‰ | 107.8 | `77×1400/1000 = 107800/1000 = `**%d** |", d77_5)
	w("")
	w("取整规则为向下取整（非四舍五入），且换算结果最小为 1，不可能出现 0 生命。")
	w("")

	// 对账二：一次人数变动前后的锁定档位与剩余生命。
	w("## 2. 人数变动前后：锁定档位与剩余生命")
	w("")
	w("场景：5 人队在副本开启瞬间入场，基础属性 `baseHealth=1000, baseDamage=100`；")
	w("战斗中先命中 700 点，随后一名队员退队，`SetPartySize(3)` 记录当前人数变为 3。")
	w("")

	tab := newTable(c, cfg)
	c.expect(tab.SetPartySize(5) == nil, "SetPartySize(5)")
	profile, err := tab.Lock(5, 1000, 100)
	c.expect(err == nil, "Lock(5,1000,100): %v", err)
	c.expect(profile.MaxHealth == 1800 && profile.MaxDamage == 140, "scenario B profile %+v", profile)

	leftBefore, err := tab.Hit(700)
	c.expect(err == nil && leftBefore == 1100, "Hit(700) left=%d", leftBefore)

	beforeTier, beforeOK := tab.LockedTier()
	beforeParty := tab.LockedPartySize()
	beforeMaxH := tab.MaxHealth()
	beforeCur := tab.CurrentHealth()
	beforeStats := tab.Stats()
	c.expect(beforeOK && beforeTier.PartySize == 5 && beforeTier.HealthPermille == 1800, "before tier %+v ok=%v", beforeTier, beforeOK)
	c.expect(beforeParty == 5 && beforeMaxH == 1800 && beforeCur == 1100, "before readings party=%d max=%d cur=%d", beforeParty, beforeMaxH, beforeCur)

	c.expect(tab.SetPartySize(3) == nil, "SetPartySize(3) after leave")
	c.expect(tab.PartySize() == 3, "current party after leave = %d", tab.PartySize())

	afterTier, afterOK := tab.LockedTier()
	afterParty := tab.LockedPartySize()
	afterMaxH := tab.MaxHealth()
	afterMaxD := tab.MaxDamage()
	afterCur := tab.CurrentHealth()
	afterStats := tab.Stats()
	c.expect(afterOK && afterTier.PartySize == 5 && afterTier.HealthPermille == 1800 && afterTier.DamagePermille == 1400,
		"after tier moved: %+v ok=%v", afterTier, afterOK)
	c.expect(afterParty == 5 && afterMaxH == 1800 && afterMaxD == 140 && afterCur == 1100,
		"after readings regrew/moved: party=%d maxH=%d maxD=%d cur=%d", afterParty, afterMaxH, afterMaxD, afterCur)
	c.expect(afterStats.Hits == 1 && afterStats.DamageDealt == 700 && afterStats.Locks == 1,
		"stats before second hit: %+v", afterStats)

	leftAfter, err := tab.Hit(200)
	c.expect(err == nil && leftAfter == 900, "Hit(200) left=%d", leftAfter)
	finalCur := tab.CurrentHealth()
	finalStats := tab.Stats()
	c.expect(finalCur == 900 && finalStats.Hits == 2 && finalStats.DamageDealt == 900,
		"final state cur=%d stats=%+v", finalCur, finalStats)

	w("| 时刻 | 当前队伍人数 `PartySize()` | 锁定人数 `LockedPartySize()` | 锁定档位 | 锁定倍率（HP/DMG） | 生命上限 | 当前生命 | 累计伤害 |")
	w("| --- | ---: | ---: | --- | --- | ---: | ---: | ---: |")
	w("| 入场锁定 `Lock(5,1000,100)` | 5 | 5 | 5 人档 | 1800‰ / 1400‰ | 1800 | 1800 | 0 |")
	w("| 命中 700 后（变动前） | 5 | 5 | 5 人档 | 1800‰ / 1400‰ | 1800 | **%d** | %d |", beforeCur, beforeStats.DamageDealt)
	w("| 退队后 `SetPartySize(3)`（变动后） | 3 | **%d** | **%s** | **%d‰ / %d‰** | **%d** | **%d** | %d |",
		afterParty, tierLabel(afterTier), afterTier.HealthPermille, afterTier.DamagePermille, afterMaxH, afterCur, afterStats.DamageDealt)
	w("| 再命中 200 后 | 3 | 5 | 5 人档 | 1800‰ / 1400‰ | 1800 | %d | %d |", finalCur, finalStats.DamageDealt)
	w("")
	w("结论：退队只把当前记录人数从 5 改成 3；锁定档位仍是入场瞬间的 5 人档，")
	w("生命上限保持 1800，已打掉的 700 点不回补（当前生命维持 1100），后续伤害继续在锁定值上结算。")
	w("")

	cf := newTable(c, cfg)
	cfProfile, err := cf.Lock(3, 1000, 100)
	c.expect(err == nil, "counterfactual lock 3: %v", err)
	regrow := cfProfile.MaxHealth - beforeCur
	w("**旧缺陷行为对照（若退队即按新人数重算）**：同一基础属性在 3 人档下上限只有 %d（1000×1500‰）。",
		cfProfile.MaxHealth)
	w("若人数变动后重新选档并把当前生命按新上限重置，上限会从 1800 改成 %d，当前生命会从 %d 回涨到 %d（回补 %d 点）；",
		cfProfile.MaxHealth, beforeCur, cfProfile.MaxHealth, regrow)
	w("现实现锁定后不再重算，人数变动后当前生命稳定在 %d，已打掉的伤害不会回补。", beforeCur)
	w("")

	// 快照跨重启。
	snap := tab.Snapshot()
	c.expect(snap.Version == 1, "snapshot version %d", snap.Version)
	restarted := newTable(c, cfg)
	c.expect(restarted.Restore(snap) == nil, "restore snapshot")
	rsTier, rsOK := restarted.LockedTier()
	c.expect(rsOK && rsTier.PartySize == 5, "restored tier %+v ok=%v", rsTier, rsOK)
	c.expect(restarted.PartySize() == 3 && restarted.LockedPartySize() == 5, "restored party sizes")
	c.expect(restarted.MaxHealth() == 1800 && restarted.MaxDamage() == 140 && restarted.CurrentHealth() == 900,
		"restored numbers max=%d dmg=%d cur=%d", restarted.MaxHealth(), restarted.MaxDamage(), restarted.CurrentHealth())
	rsStats := restarted.Stats()
	c.expect(reflect.DeepEqual(rsStats, finalStats), "restored stats %+v want %+v", rsStats, finalStats)
	rsH, err := restarted.ScaleHealth(100)
	c.expect(err == nil && rsH == 180, "restored scale health 100 = %d", rsH)
	w("**快照跨重启恢复**：`Snapshot()` 固定 `Version=1`，恢复到全新 `ScaleTable` 后，")
	w("锁定档位（5 人档 1800‰/1400‰）、锁定人数 5、当前人数 3、上限 1800/140、")
	w("当前生命 900 与统计 `{Locks:1, Hits:2, DamageDealt:900}` 原样带回，恢复后 `ScaleHealth(100)=180`。")
	w("")

	// 对账三：按档位列出掉落数量与品质。
	w("## 3. 按档位核对掉落数量与品质不变")
	w("")
	w("对每个人数档位分别建表、锁定该档后读取 `Drops()` 与 `RewardQuality()`，")
	w("并与静态配置逐项比对：")
	w("")
	w("| 锁定档位 | 档位倍率 HP/DMG | 物品编号 | 掉落数量 | 掉落品质 | 奖励品质 | 与配置一致 |")
	w("| --- | --- | --- | ---: | ---: | ---: | :---: |")

	for _, party := range []int{1, 3, 5, 8} {
		dt := newTable(c, cfg)
		dp, err := dt.Lock(party, 100, 100)
		c.expect(err == nil, "drop tier lock %d: %v", party, err)
		drops := dt.Drops()
		c.expect(reflect.DeepEqual(drops, cfg.Drops), "drops at tier %d changed: %+v", party, drops)
		c.expect(dt.RewardQuality() == cfg.RewardQuality, "reward quality at tier %d = %d", party, dt.RewardQuality())
		for _, drop := range drops {
			w("| %d 人档 | %d‰ / %d‰ | `%s` | %d | %d | %d | ✅ 原样 |",
				party, dp.HealthPermille, dp.DamagePermille,
				drop.ItemID, drop.Quantity, drop.Quality, dt.RewardQuality())
		}
	}
	w("")
	w("四个档位下掉落条目均为 `relic×1（品质 3）` 与 `core×1（品质 2）`，奖励品质恒为 3；")
	w("缩放逻辑只作用于 `MaxHealth` 与 `MaxDamage`，掉落数量、掉落品质与奖励品质不读取档位。")
	w("`Drops()`/`Tiers()` 均返回副本，调用方改写返回切片不会污染表内配置。")
	w("")

	// 自查。
	root := findRepoRoot()
	w("## 4. 自查命令与结果")
	w("")
	w("以下命令由本对账工具在仓库根目录 `%s` 实跑：", root)
	w("")
	vetOut := runGoTool(root, "vet", "./...")
	testOut := runGoTool(root, "test", "./...")
	raceOut := runGoTool(root, "test", "-race", "./...")
	c.expect(!strings.Contains(vetOut, "command failed") && !strings.Contains(vetOut, "FAIL"),
		"go vet ./... reported problems:\n%s", vetOut)
	c.expect(!strings.Contains(testOut, "FAIL") && !strings.Contains(testOut, "command failed"),
		"go test ./... failed:\n%s", testOut)
	c.expect(!strings.Contains(raceOut, "FAIL") && !strings.Contains(raceOut, "command failed"),
		"go test -race ./... failed:\n%s", raceOut)
	w("```text")
	w("$ go vet ./...")
	w("%s", vetOut)
	w("```")
	w("")
	w("```text")
	w("$ go test ./...")
	w("%s", testOut)
	w("```")
	w("")
	w("```text")
	w("$ go test -race ./...")
	w("%s", raceOut)
	w("```")
	w("")
	w("## 5. 缺陷→修复对照")
	w("")
	w("| 线上症状 | 根因 | 本实现的处理 |")
	w("| --- | --- | --- |")
	w("| 血条出现小数点后的半血 | 倍率用浮点换算并保留小数 | 千分比整数乘法后整除向下取整，结果至少为 1，全程 `int` |")
	w("| 掉落品质随人数变来变去 | 掉落/奖励与档位耦合 | `Drops()`、`RewardQuality()` 直接返回配置副本，缩放只碰生命与伤害 |")
	w("| 有人退队后怪血当场重算、打掉的一截长回来 | 人数变化触发重新选档与属性重算 | `Lock` 在开启瞬间一次写成档位与属性；之后 `SetPartySize` 只改当前人数，重复 `Lock` 返回 `ErrAlreadyLocked` |")
	w("| 并发读数落在半次结算 | 多字段无统一同步 | 锁定/命中/解锁/快照/恢复与所有读接口共用同一把 `sync.Mutex`，校验通过后在临界区内整体提交 |")
	w("| 重启后锁定状态丢失 | 无持久化快照契约 | `Snapshot` 固定 Version=1；`Restore` 校验版本、档位倍率一致性、当前生命上限与未锁定读数后整体恢复 |")
	w("")

	fmt.Print(b.String())

	if len(c.failures) > 0 {
		fmt.Fprintf(os.Stderr, "\n[reconcile] %d invariant check(s) failed:\n", len(c.failures))
		for _, failure := range c.failures {
			fmt.Fprintf(os.Stderr, "  - %s\n", failure)
		}
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "[reconcile] all reconciliation invariants verified")
}

func tierLabel(tier scale.ScaleTier) string {
	if tier.PartySize == 0 {
		return "未锁定"
	}
	return fmt.Sprintf("%d 人档（阈值 %d）", tier.PartySize, tier.PartySize)
}

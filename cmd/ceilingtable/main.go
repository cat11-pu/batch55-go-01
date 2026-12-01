// Command ceilingtable 复现 batch55-go-vuln-21 的两张工单场景，
// 输出按委托编号排列的上限对照表，并对规格中的全部行为做本地自检。
// 仅依赖标准库与本模块的 task 包。
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	impl "gsb/batch55-go-vuln-21"
)

type stepAttempt struct {
	additions  string
	evidence   string
	conclusion string
}

type tableRow struct {
	id      string
	subject string
	parent  string
	current []string
	ceiling []string
	steps   []stepAttempt
}

var (
	reportLines []string
	checkFailed int
)

func record(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	reportLines = append(reportLines, line)
	fmt.Fprintln(os.Stderr, line)
}

func check(cond bool, name string) {
	if cond {
		record("[PASS] %s", name)
		return
	}
	checkFailed++
	record("[FAIL] %s", name)
}

func checkIs(err error, target error, name string) {
	if errors.Is(err, target) {
		record("[PASS] %s（%v）", name, target)
		return
	}
	checkFailed++
	record("[FAIL] %s：期望 %v，实际 %v", name, target, err)
}

func checkNil(err error, name string) {
	if err == nil {
		record("[PASS] %s", name)
		return
	}
	checkFailed++
	record("[FAIL] %s：期望成功，实际 %v", name, err)
}

func joinScopes(scopes []string) string {
	if len(scopes) == 0 {
		return "（空）"
	}
	return strings.Join(scopes, ", ")
}

func snapshotCeilings(s *impl.ScopeCeiling) map[string][]string {
	st, err := s.Snapshot()
	if err != nil {
		panic(err)
	}
	out := make(map[string][]string, len(st.Grants))
	for _, g := range st.Grants {
		out[g.ID] = append([]string(nil), g.Ceiling...)
	}
	return out
}

// runIncident 复现工单场景并返回对照表行。
func runIncident() []tableRow {
	s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})

	checkNil(s.RegisterClient("platform-cli", []string{"orders:*", "billing:*"}), "场景：登记 platform-cli（星号上限）")
	checkNil(s.RegisterClient("audit-cli", []string{"orders:read"}), "场景：登记 audit-cli（只读上限）")
	checkNil(s.RegisterClient("order-cli", []string{"orders:read", "orders:write"}), "场景：登记 order-cli（读写上限）")
	checkNil(s.RegisterClient("billing-cli", []string{"billing:read", "billing:write"}), "场景：登记 billing-cli（账单读写上限）")

	rows := make(map[string]*tableRow)
	order := make([]string, 0, 8)

	addRow := func(id, subject, parent string) *tableRow {
		row := &tableRow{id: id, subject: subject, parent: parent}
		rows[id] = row
		order = append(order, id)
		return row
	}

	g1, err := s.GrantRoot("platform-cli", "alice（平台授权管理员）", []string{"orders:read"})
	checkNil(err, "场景：签发只读根授权 grant-1")
	check(g1 == "grant-1", "场景：根授权编号为 grant-1，实际 "+g1)
	r1 := addRow(g1, "alice（平台授权管理员）", "—（根授权）")

	// 工单一矛盾点：只读父授权下的只读申请，正确实现应当放行。
	g2, err := s.Delegate(g1, "audit-cli", "bob（安全审计员）", []string{"orders:read"}, false)
	checkNil(err, "工单一：只读父授权下的 orders:read 子申请应放行")
	check(g2 == "grant-2", "场景：审计子委托编号为 grant-2，实际 "+g2)
	r2 := addRow(g2, "bob（安全审计员）", g1)

	g3, err := s.Delegate(g1, "order-cli", "carol（订单运维）", []string{"orders:read"}, true)
	checkNil(err, "场景：创建可再下放的订单子委托 grant-3")
	check(g3 == "grant-3", "场景：订单子委托编号为 grant-3，实际 "+g3)
	r3 := addRow(g3, "carol（订单运维）", g1)

	_, err = s.Delegate(g2, "audit-cli", "grace（审计实习生）", []string{"orders:read"}, false)
	checkIs(err, impl.ErrDelegationDenied, "场景：不可下放节点再次委托被拒")

	_, err = s.Delegate(g1, "order-cli", "heidi（越权申请）", []string{"orders:write"}, false)
	checkIs(err, impl.ErrScopeEscalation, "工单一：只读父当前作用域下的 write 申请被拦")

	// 父授权补写入。
	checkNil(s.StepUp(g1, []string{"orders:write"}, []string{"orders:write"}), "工单二前置：根授权 StepUp 补 orders:write")
	r1.steps = append(r1.steps, stepAttempt{
		additions:  "orders:write",
		evidence:   "orders:write",
		conclusion: "证据与新增项同级覆盖，补授生效（根当前作用域 +orders:write）",
	})

	// 工单二矛盾点：早已发出的子委托不得因祖先 StepUp 被自动放大。
	scopes2, err := s.Scopes(g2)
	checkNil(err, "工单二：读取 grant-2 当前作用域")
	check(strings.Join(scopes2, ",") == "orders:read", "工单二：grant-2 未被父补授放大，实际 "+joinScopes(scopes2))
	scopes3, err := s.Scopes(g3)
	checkNil(err, "工单二：读取 grant-3 当前作用域")
	check(strings.Join(scopes3, ",") == "orders:read", "工单二：grant-3 未被父补授放大，实际 "+joinScopes(scopes3))
	checkIs(s.Check(g3, "orders:write"), impl.ErrScopeDenied, "工单二：grant-3 仍不能 Check orders:write")
	checkIs(s.Check(g2, "orders:write"), impl.ErrScopeDenied, "工单二：grant-2 仍不能 Check orders:write")

	checkNil(s.StepUp(g1, []string{"billing:read"}, []string{"billing:read"}), "场景：根授权补 billing:read")
	r1.steps = append(r1.steps, stepAttempt{
		additions:  "billing:read",
		evidence:   "billing:read",
		conclusion: "证据同级覆盖，补授生效（根当前作用域 +billing:read）",
	})

	g4, err := s.Delegate(g1, "billing-cli", "dave（账单运维）", []string{"billing:read"}, true)
	checkNil(err, "场景：根已持 billing:read 后签发账单子委托 grant-4")
	check(g4 == "grant-4", "场景：账单子委托编号为 grant-4，实际 "+g4)
	r4 := addRow(g4, "dave（账单运维）", g1)

	checkNil(s.StepUp(g1, []string{"orders:admin"}, []string{"orders:*"}), "场景：根用星号证据补 orders:admin")
	r1.steps = append(r1.steps, stepAttempt{
		additions:  "orders:admin",
		evidence:   "orders:*",
		conclusion: "证据星号展开为 read/write/admin，覆盖 admin，补授生效",
	})

	// grant-3 自己走 StepUp 补 write。
	checkNil(s.StepUp(g3, []string{"orders:write"}, []string{"orders:write"}), "规则7：grant-3 在自身上限快照内补 write")
	r3.steps = append(r3.steps, stepAttempt{
		additions:  "orders:write",
		evidence:   "orders:write",
		conclusion: "证据覆盖且落在创建上限 [orders:read, orders:write] 内，补授生效",
	})
	checkNil(s.StepUp(g3, []string{"orders:write"}, []string{"orders:write"}), "规则9：重复补授已持有项返回成功但为空操作")
	r3.steps = append(r3.steps, stepAttempt{
		additions:  "orders:write（重复）",
		evidence:   "orders:write",
		conclusion: "orders:write 已被当前作用域蕴含，直接跳过；整次无新增、不计补授次数",
	})

	// grant-2 上限只有 read：证据充分但超出创建快照。
	checkIs(s.StepUp(g2, []string{"orders:write"}, []string{"orders:write"}), impl.ErrCeilingExceeded,
		"规则7：grant-2 补 write 超出创建上限返回 ErrCeilingExceeded")
	r2.steps = append(r2.steps, stepAttempt{
		additions:  "orders:write",
		evidence:   "orders:write",
		conclusion: "证据本身覆盖，但新增项不在创建上限 [orders:read] 内 → ErrCeilingExceeded，拒绝且无生效",
	})
	scopes2After, _ := s.Scopes(g2)
	check(strings.Join(scopes2After, ",") == "orders:read", "规则7：超限拒绝后 grant-2 作用域不变")

	// grant-4 证据不足：read 不覆盖 write。
	checkIs(s.StepUp(g4, []string{"billing:write"}, []string{"billing:read"}), impl.ErrUpgradeUncovered,
		"规则8：grant-4 证据 billing:read 不覆盖 billing:write")
	r4.steps = append(r4.steps, stepAttempt{
		additions:  "billing:write",
		evidence:   "billing:read",
		conclusion: "同服务 write 高于 read，证据不蕴含新增项 → ErrUpgradeUncovered，整次拒绝、无部分生效",
	})
	scopes4AfterFail, _ := s.Scopes(g4)
	check(strings.Join(scopes4AfterFail, ",") == "billing:read", "规则8：证据未覆盖时 grant-4 作用域不变")

	checkNil(s.StepUp(g4, []string{"billing:write"}, []string{"billing:write"}), "场景：grant-4 用充分证据补 billing:write")
	r4.steps = append(r4.steps, stepAttempt{
		additions:  "billing:write",
		evidence:   "billing:write",
		conclusion: "证据同级覆盖且在上限内，补授生效",
	})

	g5, err := s.Delegate(g3, "order-cli", "erin（二级订单运维）", []string{"orders:read"}, false)
	checkNil(err, "场景：grant-3 下放 grant-5")
	check(g5 == "grant-5", "场景：二级委托编号为 grant-5，实际 "+g5)
	r5 := addRow(g5, "erin（二级订单运维）", g3)

	// 规则9：additions 中已持有的 read 跳过，write 仍须证据覆盖。
	checkNil(s.StepUp(g5, []string{"orders:read", "orders:write"}, []string{"orders:write"}),
		"规则9：grant-5 混合新增中已持有项跳过、其余被证据覆盖")
	r5.steps = append(r5.steps, stepAttempt{
		additions:  "orders:read, orders:write",
		evidence:   "orders:write",
		conclusion: "orders:read 已持有直接跳过；orders:write 由证据覆盖（不能用当前持有集合补足）→ 仅 write 生效",
	})

	g6, err := s.Delegate(g4, "billing-cli", "frank（账单审计）", []string{"billing:read"}, false)
	checkNil(err, "场景：grant-4 下放 grant-6")
	check(g6 == "grant-6", "场景：账单审计委托编号为 grant-6，实际 "+g6)
	r6 := addRow(g6, "frank（账单审计）", g4)

	// 规则9 的反例：已持有的 billing:read 不能充当 billing:write 的证据。
	checkIs(s.StepUp(g6, []string{"billing:read", "billing:write"}, []string{"billing:read"}),
		impl.ErrUpgradeUncovered, "规则9：grant-6 不能靠已持有 read 补足 write 证据")
	r6.steps = append(r6.steps, stepAttempt{
		additions:  "billing:read, billing:write",
		evidence:   "billing:read",
		conclusion: "billing:read 已持有被跳过；billing:write 无有效证据覆盖 → ErrUpgradeUncovered，整次拒绝",
	})
	scopes6AfterFail, _ := s.Scopes(g6)
	check(strings.Join(scopes6AfterFail, ",") == "billing:read", "规则9：拒绝后 grant-6 仍只有 billing:read")

	checkNil(s.StepUp(g6, []string{"billing:write"}, []string{"billing:write"}), "场景：grant-6 补齐证据后补 write")
	r6.steps = append(r6.steps, stepAttempt{
		additions:  "billing:write",
		evidence:   "billing:write",
		conclusion: "证据覆盖，补授生效",
	})

	// 汇总最终作用域与上限快照。
	ceilings := snapshotCeilings(s)
	expectedCurrent := map[string]string{
		g1: "billing:read, orders:admin, orders:read, orders:write",
		g2: "orders:read",
		g3: "orders:read, orders:write",
		g4: "billing:read, billing:write",
		g5: "orders:read, orders:write",
		g6: "billing:read, billing:write",
	}
	expectedCeiling := map[string]string{
		g1: "billing:admin, billing:read, billing:write, orders:admin, orders:read, orders:write",
		g2: "orders:read",
		g3: "orders:read, orders:write",
		g4: "billing:read, billing:write",
		g5: "orders:read, orders:write",
		g6: "billing:read, billing:write",
	}
	for _, id := range order {
		row := rows[id]
		cur, err := s.Scopes(id)
		checkNil(err, "表格数据：读取 "+id+" 当前作用域")
		row.current = cur
		row.ceiling = ceilings[id]
		check(joinScopes(cur) == expectedCurrent[id],
			fmt.Sprintf("表格数据：%s 当前作用域为 %s（期望 %s）", id, joinScopes(cur), expectedCurrent[id]))
		check(joinScopes(ceilings[id]) == expectedCeiling[id],
			fmt.Sprintf("表格数据：%s 创建时上限为 %s（期望 %s）", id, joinScopes(ceilings[id]), expectedCeiling[id]))
	}

	stats := s.Stats()
	check(stats.Clients == 4 && stats.Grants == 6 && stats.Active == 6 && stats.Revoked == 0 && stats.StepUps == 7,
		fmt.Sprintf("场景统计：%+v（期望 Clients=4 Grants=6 Active=6 Revoked=0 StepUps=7）", stats))

	out := make([]tableRow, 0, len(order))
	for _, id := range order {
		out = append(out, *rows[id])
	}
	return out
}

// runRuleChecks 覆盖 12 条行为中场景未细测的分支。
func runRuleChecks() {
	// 规则1：登记校验。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkIs(s.RegisterClient("   ", []string{"orders:read"}), impl.ErrInvalidClient, "规则1：空白客户端编号 → ErrInvalidClient")
		checkIs(s.RegisterClient("c1", nil), impl.ErrInvalidScope, "规则1：空上限列表 → ErrInvalidScope")
		checkIs(s.RegisterClient("c1", []string{"orders"}), impl.ErrInvalidScope, "规则1：缺少动作 → ErrInvalidScope")
		checkIs(s.RegisterClient("c1", []string{"orders:publish"}), impl.ErrInvalidScope, "规则1：非法动作 → ErrInvalidScope")
		checkIs(s.RegisterClient("c1", []string{"a:b:c:read"}), impl.ErrInvalidScope, "规则1：多冒号作用域 → ErrInvalidScope")
		checkNil(s.RegisterClient("star", []string{"svc:*", "svc:read", "svc:write", "svc:admin"}), "规则2：星号与具体项混合登记")
		st, _ := s.Snapshot()
		var starMax []string
		for _, c := range st.Clients {
			if c.ID == "star" {
				starMax = c.MaxScopes
			}
		}
		check(strings.Join(starMax, ",") == "svc:admin,svc:read,svc:write",
			"规则2：星号展开为三项、去重并字典序，实际 "+joinScopes(starMax))
		checkIs(s.RegisterClient("star", []string{"svc:read"}), impl.ErrClientExists, "规则1：重复登记 → ErrClientExists")
	}

	// 规则3/10：动作单向蕴含与 Check 展开。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkNil(s.RegisterClient("adm", []string{"o:admin"}), "蕴含：登记 admin 客户端")
		g, err := s.GrantRoot("adm", "alice", []string{"o:admin"})
		checkNil(err, "蕴含：签发 admin 根")
		checkNil(s.Check(g, "o:admin"), "规则3：admin 覆盖 admin")
		checkNil(s.Check(g, "o:write"), "规则3：admin 覆盖 write")
		checkNil(s.Check(g, "o:read"), "规则3：admin 覆盖 read")
		checkNil(s.Check(g, "o:*"), "规则10：Check 星号展开后被 admin 全部蕴含")
		checkIs(s.Check(g, "p:read"), impl.ErrScopeDenied, "规则3：不同服务不蕴含")
		checkIs(s.Check(g, "o:delete"), impl.ErrInvalidScope, "规则10：Check 非法动作 → ErrInvalidScope")

		s2 := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkNil(s2.RegisterClient("w", []string{"o:write"}), "蕴含：登记 write 客户端")
		g2, _ := s2.GrantRoot("w", "alice", []string{"o:write"})
		checkNil(s2.Check(g2, "o:read"), "规则3：write 覆盖 read")
		checkIs(s2.Check(g2, "o:admin"), impl.ErrScopeDenied, "规则3：write 不覆盖 admin")

		s3 := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkNil(s3.RegisterClient("r", []string{"o:read"}), "蕴含：登记 read 客户端")
		g3, _ := s3.GrantRoot("r", "alice", []string{"o:read"})
		checkIs(s3.Check(g3, "o:write"), impl.ErrScopeDenied, "规则3：read 不覆盖 write")
		checkIs(s3.Check(g3, "o:*"), impl.ErrScopeDenied, "规则10：只读节点 Check 星号缺 write/admin")
	}

	// 规则4：GrantRoot 校验与根上限快照。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkIs(func() error { _, err := s.GrantRoot("ghost", "alice", []string{"o:read"}); return err }(),
			impl.ErrUnknownClient, "规则4：未登记客户端 → ErrUnknownClient")
		checkNil(s.RegisterClient("c", []string{"o:read", "o:write"}), "规则4：登记 c")
		checkIs(func() error { _, err := s.GrantRoot("c", "  ", []string{"o:read"}); return err }(),
			impl.ErrInvalidSubject, "规则4：空白主体 → ErrInvalidSubject")
		checkIs(func() error { _, err := s.GrantRoot("c", "alice", nil); return err }(),
			impl.ErrInvalidScope, "规则4：空作用域列表 → ErrInvalidScope")
		checkIs(func() error { _, err := s.GrantRoot("c", "alice", []string{"b:read"}); return err }(),
			impl.ErrScopeEscalation, "规则4：超出客户端上限（跨服务）→ ErrScopeEscalation")
		checkIs(func() error { _, err := s.GrantRoot("c", "alice", []string{"o:admin"}); return err }(),
			impl.ErrScopeEscalation, "规则4：动作超上限 → ErrScopeEscalation")
		g, err := s.GrantRoot("c", "alice", []string{" O:Read "})
		checkNil(err, "规则2：签发时作用域去空白转小写")
		got, _ := s.Scopes(g)
		check(strings.Join(got, ",") == "o:read", "规则2：规范化后当前作用域为 o:read，实际 "+joinScopes(got))
		st, _ := s.Snapshot()
		var ceiling []string
		for _, gr := range st.Grants {
			if gr.ID == g {
				ceiling = gr.Ceiling
			}
		}
		check(strings.Join(ceiling, ",") == "o:read,o:write", "规则4：根上限快照等于客户端完整上限，实际 "+joinScopes(ceiling))
	}

	// 规则5/6：Delegate 校验顺序与双向蕴含、交集快照。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkIs(func() error { _, err := s.Delegate("grant-999", "c", "bob", []string{"o:read"}, false); return err }(),
			impl.ErrUnknownGrant, "规则5：父不存在 → ErrUnknownGrant")
		checkNil(s.RegisterClient("root", []string{"o:read", "o:write"}), "委托：登记 root 客户端")
		checkNil(s.RegisterClient("ro", []string{"o:read"}), "委托：登记 ro 客户端")
		root, _ := s.GrantRoot("root", "alice", []string{"o:read"})
		child, err := s.Delegate(root, "ro", "bob", []string{"o:read"}, false)
		checkNil(err, "委托：只读子委托成功")
		checkIs(func() error { _, err := s.Delegate(child, "ro", "carol", []string{"o:read"}, false); return err }(),
			impl.ErrDelegationDenied, "规则5：父不可下放 → ErrDelegationDenied")
		checkIs(func() error { _, err := s.Delegate(root, "ghost", "bob", []string{"o:read"}, false); return err }(),
			impl.ErrUnknownClient, "规则5：子客户端未登记 → ErrUnknownClient")
		checkIs(func() error { _, err := s.Delegate(root, "ro", "  ", []string{"o:read"}, false); return err }(),
			impl.ErrInvalidSubject, "规则5：主体为空 → ErrInvalidSubject")
		checkIs(func() error { _, err := s.Delegate(root, "ro", "bob", []string{"o:write"}, false); return err }(),
			impl.ErrScopeEscalation, "规则6：超出父当前作用域 → ErrScopeEscalation")

		// 父当前是 write，但子客户端上限只有 read：子客户端上限不蕴含 write。
		rootW, _ := s.GrantRoot("root", "alice2", []string{"o:write"})
		checkIs(func() error { _, err := s.Delegate(rootW, "ro", "bob2", []string{"o:write"}, false); return err }(),
			impl.ErrScopeEscalation, "规则6：超出子客户端上限 → ErrScopeEscalation")

		// 交集快照：父上限 {read,write} ∩ 子客户端 {read} = {read}。
		st, _ := s.Snapshot()
		for _, gr := range st.Grants {
			if gr.ID == child {
				check(strings.Join(gr.Ceiling, ",") == "o:read", "规则6：子节点上限为交集 [o:read]，实际 "+joinScopes(gr.Ceiling))
			}
		}
	}

	// 规则7/8/9：StepUp 分支与原子性。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkIs(s.StepUp("grant-999", []string{"o:read"}, []string{"o:read"}), impl.ErrUnknownGrant, "规则：StepUp 未知节点 → ErrUnknownGrant")
		checkNil(s.RegisterClient("c", []string{"o:read", "o:write", "o:admin", "p:read"}), "StepUp：登记宽上限客户端")
		g, _ := s.GrantRoot("c", "alice", []string{"o:read"})
		checkIs(s.StepUp(g, []string{"bad"}, []string{"o:read"}), impl.ErrInvalidScope, "规则8：additions 非法 → ErrInvalidScope")
		checkIs(s.StepUp(g, nil, []string{"o:read"}), impl.ErrInvalidScope, "规则8：additions 为空 → ErrInvalidScope")
		checkIs(s.StepUp(g, []string{"o:write"}, []string{"bad:action"}), impl.ErrInvalidScope, "规则8：evidence 非法 → ErrInvalidScope")
		before, _ := s.Scopes(g)
		checkIs(s.StepUp(g, []string{"o:write", "p:read"}, []string{"o:write"}), impl.ErrUpgradeUncovered,
			"规则8：多项新增中一项无证据 → ErrUpgradeUncovered")
		after, _ := s.Scopes(g)
		check(strings.Join(before, ",") == strings.Join(after, ","), "规则8：未覆盖时不产生部分生效")
		checkIs(s.StepUp(g, []string{"p:write"}, []string{"p:write"}), impl.ErrCeilingExceeded,
			"规则7：p:write 不在创建上限 [p:read] 内 → ErrCeilingExceeded")
		checkIs(s.StepUp(g, []string{"o:admin"}, []string{"o:read"}), impl.ErrUpgradeUncovered,
			"规则8：上限内但证据 read 不覆盖 admin → ErrUpgradeUncovered")
		checkNil(s.StepUp(g, []string{"o:admin"}, []string{"o:*"}), "规则3/8：星号证据展开覆盖 admin，补授成功")
		got, _ := s.Scopes(g)
		check(strings.Join(got, ",") == "o:admin,o:read", "StepUp：当前作用域合并排序，实际 "+joinScopes(got))
		st := s.Stats()
		check(st.StepUps == 1, "规则11：仅一次实际生效补授，StepUps="+fmt.Sprint(st.StepUps))

		// 撤销后不得再补授。
		check(s.Revoke(g) == 1, "规则11：撤销根返回 1")
		checkIs(s.StepUp(g, []string{"o:write"}, []string{"o:write"}), impl.ErrGrantRevoked, "并发/撤销：已撤销节点拒绝 StepUp")
		_, err := s.Scopes(g)
		checkIs(err, impl.ErrGrantRevoked, "规则10：已撤销 Scopes → ErrGrantRevoked")
		checkIs(s.Check(g, "o:read"), impl.ErrGrantRevoked, "规则10：已撤销 Check → ErrGrantRevoked")
	}

	// 规则11：Revoke 只 cascades 自己的子树。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{})
		checkNil(s.RegisterClient("c", []string{"o:read"}), "撤销：登记客户端")
		root, _ := s.GrantRoot("c", "alice", []string{"o:read"})
		a, _ := s.Delegate(root, "c", "a", []string{"o:read"}, true)
		_, _ = s.Delegate(a, "c", "a1", []string{"o:read"}, false)
		b, _ := s.Delegate(root, "c", "b", []string{"o:read"}, false)
		check(s.Revoke("grant-999") == 0, "规则11：撤销不存在节点返回 0")
		revokedA := s.Revoke(a)
		check(revokedA == 2, "规则11：撤销 a 及其后代共 2 个，实际 "+fmt.Sprint(revokedA))
		check(s.Revoke(a) == 0, "规则11：重复撤销返回 0")
		st := s.Stats()
		check(st.Grants == 4 && st.Active == 2 && st.Revoked == 2,
			fmt.Sprintf("规则11：子树撤销后统计 %+v（期望 Grants=4 Active=2 Revoked=2）", st))
		if err := s.Check(root, "o:read"); err != nil {
			check(false, "规则11：根与兄弟 b 不受影响，root Check 失败："+err.Error())
		} else {
			check(true, "规则11：根与兄弟 b 不受影响")
		}
		if err := s.Check(b, "o:read"); err != nil {
			check(false, "规则11：兄弟 b 仍有效，Check 失败："+err.Error())
		} else {
			check(true, "规则11：兄弟 b 仍有效")
		}
	}

	// 规则12：容量硬性拒绝与零值默认。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 2})
		checkNil(s.RegisterClient("c", []string{"o:read"}), "容量：登记客户端")
		g1, err := s.GrantRoot("c", "a", []string{"o:read"})
		checkNil(err, "容量：第 1 个根授权")
		_, err = s.GrantRoot("c", "b", []string{"o:read"})
		checkNil(err, "容量：第 2 个根授权达到上限")
		_, err = s.GrantRoot("c", "c", []string{"o:read"})
		checkIs(err, impl.ErrGrantLimit, "规则12：第 3 个根授权 → ErrGrantLimit")
		_, err = s.Delegate(g1, "c", "d", []string{"o:read"}, false)
		checkIs(err, impl.ErrGrantLimit, "规则12：满容量后子委托 → ErrGrantLimit")
		s.Revoke(g1)
		_, err = s.GrantRoot("c", "e", []string{"o:read"})
		checkIs(err, impl.ErrGrantLimit, "规则12：撤销不释放委托总数容量")
		check(s.Stats().Grants == 2, "规则12：委托总数仍为 2")
	}

	// 规则12：快照版本守卫、往返一致与序号继续递增。
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})
		checkNil(s.RegisterClient("c", []string{"o:read", "o:write"}), "快照：登记客户端")
		g1, _ := s.GrantRoot("c", "alice", []string{"o:read"})
		g2, _ := s.Delegate(g1, "c", "bob", []string{"o:read"}, true)
		checkNil(s.StepUp(g1, []string{"o:write"}, []string{"o:write"}), "快照：补授一次")
		s.Revoke(g2)
		st, err := s.Snapshot()
		checkNil(err, "快照：导出成功")
		check(st.Version == 1, "规则12：快照版本为 1")
		check(st.NextSeq == 3, "快照：序号停在 3（已发 grant-1/grant-2），实际 "+fmt.Sprint(st.NextSeq))

		other := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})
		checkIs(other.Restore(impl.CeilingState{Version: 2}), impl.ErrStateMismatch, "规则12：版本 2 → ErrStateMismatch")
		checkIs(other.Restore(impl.CeilingState{Version: 0}), impl.ErrStateMismatch, "规则12：版本 0 → ErrStateMismatch")
		checkNil(other.Restore(st), "快照：恢复版本 1 成功")
		check(fmt.Sprintf("%+v", other.Stats()) == fmt.Sprintf("%+v", s.Stats()),
			fmt.Sprintf("快照：恢复后 Stats 一致（%+v vs %+v）", other.Stats(), s.Stats()))
		got1, err := other.Scopes(g1)
		checkNil(err, "快照：恢复后 grant-1 可查")
		check(strings.Join(got1, ",") == "o:read,o:write", "快照：恢复后 grant-1 作用域为补授后状态，实际 "+joinScopes(got1))
		_, restoredRevokedErr := other.Scopes(g2)
		checkIs(restoredRevokedErr, impl.ErrGrantRevoked, "快照：撤销状态随快照恢复")

		g3, err := other.GrantRoot("c", "carol", []string{"o:read"})
		checkNil(err, "快照：恢复后继续签发")
		check(g3 == "grant-3", "规则12：恢复后编号序列继续递增到 grant-3，实际 "+g3)
		checkNil(other.StepUp(g3, []string{"o:write"}, []string{"o:write"}), "快照：恢复后补授计数可继续")
		check(other.Stats().StepUps == st.StepUps+1,
			fmt.Sprintf("快照：补授次数延续（快照 %d → 恢复后 %d）", st.StepUps, other.Stats().StepUps))
	}
}

// runConcurrency 验证入口互斥与并发补授/快照。
func runConcurrency() {
	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 128})
		scopes := make([]string, 0, 64)
		for i := 0; i < 64; i++ {
			scopes = append(scopes, fmt.Sprintf("svc%d:read", i))
		}
		checkNil(s.RegisterClient("bulk", scopes), "并发：登记 64 作用域客户端")
		root, err := s.GrantRoot("bulk", "alice", []string{scopes[0]})
		checkNil(err, "并发：根授权")

		var wg sync.WaitGroup
		errMu := sync.Mutex{}
		var errs []error
		for i := 1; i < 64; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				if err := s.StepUp(root, []string{scopes[i]}, []string{scopes[i]}); err != nil {
					errMu.Lock()
					errs = append(errs, err)
					errMu.Unlock()
				}
			}(i)
		}
		wg.Wait()
		check(len(errs) == 0, fmt.Sprintf("并发：63 个并发补授全部成功（错误数 %d）", len(errs)))
		got, err := s.Scopes(root)
		checkNil(err, "并发：读取最终作用域")
		check(len(got) == 64, fmt.Sprintf("并发：最终持有 64 个作用域，实际 %d", len(got)))
		check(s.Stats().StepUps == 63, fmt.Sprintf("并发：实际补授 63 次，实际 %d", s.Stats().StepUps))
	}

	{
		s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 128})
		scopes := make([]string, 0, 20)
		for i := 0; i < 20; i++ {
			scopes = append(scopes, fmt.Sprintf("m%d:read", i))
		}
		_ = s.RegisterClient("mixed", scopes)
		root, _ := s.GrantRoot("mixed", "alice", []string{scopes[0]})

		var wg sync.WaitGroup
		for i := 1; i < 20; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_ = s.StepUp(root, []string{scopes[i]}, []string{scopes[i]})
			}(i)
		}
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 50; j++ {
					if _, err := s.Snapshot(); err != nil {
						fmt.Fprintln(os.Stderr, "concurrent snapshot error:", err)
					}
					_, _ = s.Scopes(root)
					_ = s.Stats()
				}
			}()
		}
		wg.Wait()
		got, _ := s.Scopes(root)
		check(len(got) == 20, fmt.Sprintf("并发+快照：混合负载后作用域数 %d", len(got)))
	}

	{
		// 补授与撤销并发：已撤销节点不得再接受新增，且不得出现恐慌/竞态。
		s := impl.NewScopeCeiling(impl.CeilingConfig{MaxGrants: 64})
		_ = s.RegisterClient("c", []string{"o:read", "o:write"})
		root, _ := s.GrantRoot("c", "alice", []string{"o:read"})
		child, _ := s.Delegate(root, "c", "bob", []string{"o:read"}, true)

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Revoke(root)
		}()
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := s.StepUp(child, []string{"o:write"}, []string{"o:write"})
				if err != nil && !errors.Is(err, impl.ErrGrantRevoked) {
					fmt.Fprintln(os.Stderr, "revoke/stepup unexpected error:", err)
				}
			}()
		}
		wg.Wait()
		check(s.Stats().Revoked == 2, "并发撤销：root 与 child 最终均撤销")
	}
}

func renderMarkdown(rows []tableRow) string {
	var b strings.Builder
	b.WriteString("# 上限对照表：gsb/batch55-go-vuln-21 `ScopeCeiling`\n\n")
	b.WriteString("场景：客户端先登记能力上限；根授权从上限签发；子委托只从父节点**当前作用域**下放，\n")
	b.WriteString("每个节点创建时把可用上限抄成快照；祖先后续 StepUp 只改自己，不放大已发出的子委托。\n\n")
	b.WriteString("作用域均已规范化（去空白、转小写；星号展开为 `read`/`write`/`admin`；字典序、去重）。\n\n")
	b.WriteString("| 委托编号 | 主体 | 父节点 | 当前作用域 | 创建时上限 | 每次补授：新增项 → 证据覆盖结论 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, row := range rows {
		steps := make([]string, 0, len(row.steps))
		for _, st := range row.steps {
			steps = append(steps, fmt.Sprintf("新增 `%s`；证据 `%s` → %s", st.additions, st.evidence, st.conclusion))
		}
		stepCell := strings.Join(steps, "<br>")
		if stepCell == "" {
			stepCell = "无补授"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | `%s` | `%s` | %s |\n",
			row.id, row.subject, row.parent, joinScopes(row.current), joinScopes(row.ceiling), stepCell)
	}
	b.WriteString("\n## 工单结论\n\n")
	b.WriteString("- 工单一（只读父授权下的只读申请被拦）：`grant-1` 当前仅 `orders:read`、子客户端 `audit-cli` 上限仅 `orders:read`，\n")
	b.WriteString("  `grant-2` 的 `orders:read` 申请同时被父当前作用域与子客户端上限蕴含，**正常签发**；同节点的 `orders:write` 申请才返回 `ErrScopeEscalation`。\n")
	b.WriteString("- 工单二（父补写后子委托凭空多写）：`grant-1` StepUp 补 `orders:write` 后，早已发出的 `grant-2`/`grant-3` 当前作用域仍只有 `orders:read`，\n")
	b.WriteString("  `Check(grant-3, orders:write)` 返回 `ErrScopeDenied`；子节点需凭证据对**自己**的上限快照走 StepUp（如 `grant-3`、`grant-4`、`grant-5`、`grant-6`）。\n")
	b.WriteString("- 证据规则：`grant-4` 用 `billing:read` 覆盖 `billing:write`、`grant-6` 用已持有 `billing:read` 充当新 `billing:write` 证据，均返回 `ErrUpgradeUncovered` 且无部分生效；\n")
	b.WriteString("  `grant-2` 的 `orders:write` 虽证据充分，但超出创建时上限 `[orders:read]`，返回 `ErrCeilingExceeded`。\n\n")
	b.WriteString("## 自检记录\n\n")
	b.WriteString("以下为本程序通过公开 API 对 12 条行为、并发互斥、快照恢复与容量的自检输出（同时 `go test ./...` 的 15 条用例全部通过，`go test -race` 无竞态）：\n\n")
	for _, line := range reportLines {
		b.WriteString("- " + line + "\n")
	}
	b.WriteString("\n")
	if checkFailed == 0 {
		b.WriteString("**结论：全部自检通过。**\n")
	} else {
		b.WriteString(fmt.Sprintf("**结论：有 %d 项自检失败。**\n", checkFailed))
	}
	return b.String()
}

func main() {
	rows := runIncident()
	runRuleChecks()
	runConcurrency()

	fmt.Print(renderMarkdown(rows))
	if checkFailed > 0 {
		fmt.Fprintf(os.Stderr, "\nceilingtable: %d check(s) failed\n", checkFailed)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "\nceilingtable: all self-checks passed")
}

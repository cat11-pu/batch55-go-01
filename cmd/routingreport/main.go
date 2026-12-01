// Command routingreport replays the nine-domain expansion incident against
// the real task.RealmTable and emits the routing/provisioning comparison
// table as Markdown. It also acts as an end-to-end invariant check: any
// wrong route, conflict trace or recovery mismatch exits non-zero.
package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	impl "gsb/batch55-go-auth-10"
)

type realmSeed struct {
	EntityID string
	Name     string
}

type domainSeed struct {
	Domain   string
	EntityID string
	Verified bool
}

type mailCase struct {
	Email        string
	Subject      string
	WantDomain   string
	WantMatched  string
	WantEntity   string
	WantOutcome  string // created | conflict | subject-taken | route-only
	WantAccount  string
	ScenarioNote string
}

type provisionOutcome struct {
	Kind   string
	Result impl.ProvisionResult
	Err    error
}

type reportRow struct {
	Case      mailCase
	Decision  impl.RouteDecision
	Provision provisionOutcome
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "routingreport check failed: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	checks := make([]string, 0, 16)
	check := func(name string, ok bool, detail string) {
		if !ok {
			panic(fmt.Sprintf("check failed: %s (%s)", name, detail))
		}
		if detail == "" {
			checks = append(checks, fmt.Sprintf("- PASS `%s`", name))
		} else {
			checks = append(checks, fmt.Sprintf("- PASS `%s` — %s", name, detail))
		}
	}

	tbl := impl.NewRealmTable("idp-group")

	realms := []realmSeed{
		{"idp-group", "集团统一默认身份提供方"},
		{"idp-acme", "Acme 总部 IdP（旧域 1）"},
		{"idp-acme-cn", "Acme 中国 IdP（旧域 2）"},
		{"idp-globex", "Globex IdP（旧域 3）"},
		{"idp-initech", "Initech IdP（扩域 4）"},
		{"idp-umbrella", "Umbrella IdP（扩域 5）"},
		{"idp-hooli", "Hooli IdP（扩域 6）"},
		{"idp-wayne", "Wayne Enterprises IdP（扩域 7）"},
		{"idp-stark", "Stark Industries IdP（扩域 8）"},
		{"idp-nexus", "Nexus Group IdP（扩域 9）"},
		{"idp-shanghai", "Nexus 上海区域 IdP（子域后缀）"},
		{"idp-it-legacy", "IT 遗留 IdP（未验证子域诱饵）"},
	}
	for _, realm := range realms {
		if err := tbl.RegisterRealm(realm.EntityID, realm.Name); err != nil {
			return fmt.Errorf("register %s: %w", realm.EntityID, err)
		}
	}

	domains := []domainSeed{
		{"acme.com", "idp-acme", true},
		{"acme.cn", "idp-acme-cn", true},
		{"globex.com", "idp-globex", true},
		{"initech.com", "idp-initech", true},
		{"umbrella.com", "idp-umbrella", true},
		{"hooli.com", "idp-hooli", true},
		{"wayne.com", "idp-wayne", true},
		{"stark.com", "idp-stark", true},
		{"nexus-group.com", "idp-nexus", true},
		{"shanghai.nexus-group.com", "idp-shanghai", true},
		{"it.nexus-group.com", "idp-it-legacy", false},
	}
	for _, domain := range domains {
		if err := tbl.AddDomain(domain.Domain, domain.EntityID); err != nil {
			return fmt.Errorf("add domain %s: %w", domain.Domain, err)
		}
		if domain.Verified {
			if err := tbl.VerifyDomain(domain.Domain); err != nil {
				return fmt.Errorf("verify %s: %w", domain.Domain, err)
			}
		}
	}

	// IT 把三位同名员工临时放进的本地账号。
	localNames := []string{"zhang.wei", "li.na", "wang.fang"}
	for _, name := range localNames {
		if err := tbl.AddLocalAccount(name); err != nil {
			return fmt.Errorf("add local account %s: %w", name, err)
		}
	}

	cases := []mailCase{
		{
			Email: "zhang.wei@acme.com", Subject: "saml:zhang.wei@acme",
			WantDomain: "acme.com", WantMatched: "acme.com", WantEntity: "idp-acme",
			WantOutcome: "conflict", WantAccount: "zhang.wei",
			ScenarioNote: "旧域 1 精确命中；与 IT 预置本地账号同名",
		},
		{
			Email: "li.na@acme.cn", Subject: "saml:li.na@acme-cn",
			WantDomain: "acme.cn", WantMatched: "acme.cn", WantEntity: "idp-acme-cn",
			WantOutcome: "conflict", WantAccount: "li.na",
			ScenarioNote: "旧域 2 精确命中；同名本地账号",
		},
		{
			Email: "wang.fang@mail.acme.com", Subject: "saml:wang.fang@mail-acme",
			WantDomain: "mail.acme.com", WantMatched: "acme.com", WantEntity: "idp-acme",
			WantOutcome: "conflict", WantAccount: "wang.fang",
			ScenarioNote: "子域经点号后缀命中 acme.com；同名本地账号",
		},
		{
			Email: "john.smith@globex.com", Subject: "saml:john.smith@globex",
			WantDomain: "globex.com", WantMatched: "globex.com", WantEntity: "idp-globex",
			WantOutcome: "created", WantAccount: "john.smith",
			ScenarioNote: "旧域 3 首次联合建号",
		},
		{
			Email: "ada.lovelace@initech.com", Subject: "saml:ada.lovelace@initech",
			WantDomain: "initech.com", WantMatched: "initech.com", WantEntity: "idp-initech",
			WantOutcome: "created", WantAccount: "ada.lovelace",
			ScenarioNote: "扩域 4 首次联合建号",
		},
		{
			Email: "oswald@umbrella.com", Subject: "saml:oswald@umbrella",
			WantDomain: "umbrella.com", WantMatched: "umbrella.com", WantEntity: "idp-umbrella",
			WantOutcome: "created", WantAccount: "oswald",
			ScenarioNote: "扩域 5 首次联合建号",
		},
		{
			Email: "gavin.belson@hooli.com", Subject: "saml:gavin.belson@hooli",
			WantDomain: "hooli.com", WantMatched: "hooli.com", WantEntity: "idp-hooli",
			WantOutcome: "created", WantAccount: "gavin.belson",
			ScenarioNote: "扩域 6 首次联合建号",
		},
		{
			Email: "bruce.wayne@wayne.com", Subject: "saml:bruce.wayne@wayne",
			WantDomain: "wayne.com", WantMatched: "wayne.com", WantEntity: "idp-wayne",
			WantOutcome: "created", WantAccount: "bruce.wayne",
			ScenarioNote: "扩域 7 首次联合建号",
		},
		{
			Email: "tony.stark@stark.com", Subject: "saml:tony.stark@stark",
			WantDomain: "stark.com", WantMatched: "stark.com", WantEntity: "idp-stark",
			WantOutcome: "created", WantAccount: "tony.stark",
			ScenarioNote: "扩域 8 首次联合建号",
		},
		{
			Email: "lin.yi@a.shanghai.nexus-group.com", Subject: "saml:lin.yi@sh-nexus",
			WantDomain: "a.shanghai.nexus-group.com", WantMatched: "shanghai.nexus-group.com", WantEntity: "idp-shanghai",
			WantOutcome: "created", WantAccount: "lin.yi",
			ScenarioNote: "同时匹配 nexus-group.com 与 shanghai.nexus-group.com，最长后缀胜出",
		},
		{
			Email: "chen.mo@it.nexus-group.com", Subject: "saml:chen.mo@it-nexus",
			WantDomain: "it.nexus-group.com", WantMatched: "nexus-group.com", WantEntity: "idp-nexus",
			WantOutcome: "created", WantAccount: "chen.mo",
			ScenarioNote: "更长的 it.nexus-group.com 未验证，不参与竞争，回退到已验证父域",
		},
		{
			Email: "zhao.lei@Hooli.COM", Subject: "saml:zhao.lei@hooli",
			WantDomain: "hooli.com", WantMatched: "hooli.com", WantEntity: "idp-hooli",
			WantOutcome: "created", WantAccount: "zhao.lei",
			ScenarioNote: "大小写域名统一小写后精确命中",
		},
		{
			Email:      "intern@example.net",
			WantDomain: "example.net", WantMatched: "", WantEntity: "idp-group",
			WantOutcome:  "route-only",
			ScenarioNote: "未登记域，回落集团默认 IdP，MatchedDomain 为空",
		},
		{
			Email:      "m.chen@old-company.com",
			WantDomain: "old-company.com", WantMatched: "", WantEntity: "idp-group",
			WantOutcome:  "route-only",
			ScenarioNote: "并购公司域名尚未登记验证，回落默认 IdP",
		},
		{
			Email: "contractor@partner.org", Subject: "saml:contractor@partner",
			WantDomain: "partner.org", WantMatched: "", WantEntity: "idp-group",
			WantOutcome: "created", WantAccount: "contractor",
			ScenarioNote: "合作方域名无命中，在默认 IdP 首次建号",
		},
		{
			Email: "ada.l@initech.com", Subject: "saml:ada.lovelace@initech",
			WantDomain: "initech.com", WantMatched: "initech.com", WantEntity: "idp-initech",
			WantOutcome:  "subject-taken",
			ScenarioNote: "同一外部 subject 已归属 ada.lovelace，不得改挂到 ada.l",
		},
	}

	rows := make([]reportRow, 0, len(cases))
	conflictNames := make([]string, 0)
	fallbackEmails := make([]impl.RouteDecision, 0)
	createdSubjects := make(map[string]string)

	for _, mc := range cases {
		decision, err := tbl.Route(mc.Email)
		if err != nil {
			return fmt.Errorf("Route(%q): %w", mc.Email, err)
		}
		check("route-fields:"+mc.Email,
			decision.Domain == mc.WantDomain &&
				decision.MatchedDomain == mc.WantMatched &&
				decision.EntityID == mc.WantEntity &&
				decision.Email == mc.Email,
			fmt.Sprintf("got %+v want domain=%s matched=%s entity=%s", decision, mc.WantDomain, mc.WantMatched, mc.WantEntity))
		if decision.MatchedDomain == "" {
			fallbackEmails = append(fallbackEmails, decision)
		}

		outcome := provisionOutcome{Kind: "route-only"}
		if mc.Subject != "" {
			res, perr := tbl.Provision(mc.Email, mc.Subject)
			outcome.Result = res
			outcome.Err = perr
			switch mc.WantOutcome {
			case "created":
				if perr != nil || !res.Created || res.Account != mc.WantAccount || res.EntityID != mc.WantEntity || res.Subject != mc.Subject {
					panic(fmt.Sprintf("expected created %s for %s, got %+v err=%v", mc.WantAccount, mc.Email, res, perr))
				}
				outcome.Kind = "created"
				createdSubjects[mc.Subject] = mc.WantAccount
			case "conflict":
				if !errors.Is(perr, impl.ErrAccountConflict) {
					panic(fmt.Sprintf("expected ErrAccountConflict for %s, got %v", mc.Email, perr))
				}
				outcome.Kind = "conflict"
				conflictNames = append(conflictNames, mc.WantAccount)
			case "subject-taken":
				if !errors.Is(perr, impl.ErrSubjectTaken) {
					panic(fmt.Sprintf("expected ErrSubjectTaken for %s, got %v", mc.Email, perr))
				}
				outcome.Kind = "subject-taken"
			default:
				panic(fmt.Sprintf("case %s has subject but outcome %s", mc.Email, mc.WantOutcome))
			}
		} else if mc.WantOutcome != "route-only" {
			panic(fmt.Sprintf("case %s wants %s but has no subject", mc.Email, mc.WantOutcome))
		}
		rows = append(rows, reportRow{Case: mc, Decision: decision, Provision: outcome})
	}

	// Snapshot the business counters right after the table-driven run, before
	// the repeated-route stability checks add more Route calls.
	businessStats := tbl.Stats()

	// Conflict atomicity: local accounts untouched, failed subjects unbound.
	for _, name := range localNames {
		account, ok := tbl.Lookup(name)
		check("local-intact:"+name, ok && account.Local && account.Subject == "",
			fmt.Sprintf("account=%+v ok=%v", account, ok))
	}
	for _, mc := range cases {
		if mc.WantOutcome == "conflict" {
			if owner, ok := tbl.Owner(mc.Subject); ok {
				panic(fmt.Sprintf("conflict subject %s leaked ownership to %q", mc.Subject, owner))
			}
		}
	}
	check("conflict-count", tbl.Stats().Conflicts == len(localNames), fmt.Sprintf("stats=%+v", tbl.Stats()))

	// Subject-taken ownership must remain on the first account.
	if owner, ok := tbl.Owner("saml:ada.lovelace@initech"); !ok || owner != "ada.lovelace" {
		panic(fmt.Sprintf("subject ownership changed: owner=%q ok=%v", owner, ok))
	}

	// Repeated routing is stable.
	for _, mc := range cases {
		for i := 0; i < 10; i++ {
			again, err := tbl.Route(mc.Email)
			if err != nil {
				return fmt.Errorf("repeat Route(%q): %w", mc.Email, err)
			}
			if again != rows[rowIndex(rows, mc.Email)].Decision {
				panic(fmt.Sprintf("unstable route for %s: %+v vs %+v", mc.Email, again, rows[rowIndex(rows, mc.Email)].Decision))
			}
		}
	}
	check("stable-routing", true, fmt.Sprintf("%d 个邮箱各重复 10 次结果一致", len(cases)))

	// Invalid emails must be rejected and never counted as routes.
	invalidEmails := []string{"no-at-sign", "@acme.com", "bob@", "bob@acme"}
	for _, email := range invalidEmails {
		if _, err := tbl.Route(email); !errors.Is(err, impl.ErrInvalidEmail) {
			panic(fmt.Sprintf("invalid email %q returned %v", email, err))
		}
	}
	check("invalid-emails", true, fmt.Sprintf("%d 个非法邮箱均返回 ErrInvalidEmail", len(invalidEmails)))

	check("stats-gauges",
		businessStats.Realms == len(realms) && businessStats.Domains == len(domains) && businessStats.Verified == len(domains)-1 &&
			businessStats.Accounts == len(localNames)+len(createdSubjects) && businessStats.Provisions == len(createdSubjects) &&
			businessStats.Conflicts == len(localNames),
		fmt.Sprintf("stats=%+v", businessStats))

	// Restart recovery: snapshot -> brand-new instance -> restore.
	snap := tbl.Snapshot()
	if snap.Version != 1 {
		panic(fmt.Sprintf("snapshot version=%d", snap.Version))
	}
	restored := impl.NewRealmTable("idp-other-after-restart")
	if err := restored.Restore(snap); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	for _, row := range rows {
		again, err := restored.Route(row.Case.Email)
		if err != nil {
			return fmt.Errorf("restored Route(%q): %w", row.Case.Email, err)
		}
		if again.Domain != row.Decision.Domain || again.MatchedDomain != row.Decision.MatchedDomain ||
			again.EntityID != row.Decision.EntityID {
			panic(fmt.Sprintf("recovery route mismatch for %s: %+v vs %+v", row.Case.Email, again, row.Decision))
		}
	}
	for subject, account := range createdSubjects {
		owner, ok := restored.Owner(subject)
		if !ok || owner != account {
			panic(fmt.Sprintf("recovery owner mismatch subject=%s owner=%q ok=%v want %s", subject, owner, ok, account))
		}
	}
	for _, name := range localNames {
		account, ok := restored.Lookup(name)
		if !ok || !account.Local {
			panic(fmt.Sprintf("recovery local account %s missing: %+v ok=%v", name, account, ok))
		}
	}
	restoredStats := restored.Stats()
	check("restart-recovery",
		restoredStats.Realms == businessStats.Realms && restoredStats.Domains == businessStats.Domains &&
			restoredStats.Verified == businessStats.Verified && restoredStats.Accounts == businessStats.Accounts &&
			restoredStats.Provisions == businessStats.Provisions && restoredStats.Conflicts == businessStats.Conflicts,
		fmt.Sprintf("restored stats=%+v", restoredStats))

	sort.Strings(conflictNames)
	sort.Slice(fallbackEmails, func(i, j int) bool { return fallbackEmails[i].Email < fallbackEmails[j].Email })

	fmt.Println(renderReport(rows, fallbackEmails, conflictNames, invalidEmails, businessStats, restoredStats, checks))
	return nil
}

func rowIndex(rows []reportRow, email string) int {
	for i, row := range rows {
		if row.Case.Email == email {
			return i
		}
	}
	return -1
}

func outcomeText(outcome provisionOutcome) string {
	switch outcome.Kind {
	case "created":
		return fmt.Sprintf("建号成功 `%s`（Created=true）", outcome.Result.Account)
	case "conflict":
		return "冲突拦截 `ErrAccountConflict`（不建号、不绑定）"
	case "subject-taken":
		return "归属冲突 `ErrSubjectTaken`（归属保持不变）"
	default:
		return "未触发建号"
	}
}

func renderReport(
	rows []reportRow,
	fallback []impl.RouteDecision,
	conflictNames []string,
	invalidEmails []string,
	stats impl.RealmStats,
	restoredStats impl.RealmStats,
	checks []string,
) string {
	var b strings.Builder
	b.WriteString("# 路由与建号对照表：九个邮箱域名扩容后的联合登录修正\n\n")
	b.WriteString("> 数据由 `cmd/routingreport/main.go` 调用包 `task`（模块 `gsb/batch55-go-auth-10`）的真实 `RealmTable` 生成；\n")
	b.WriteString("> 所有路由、建号、冲突与恢复断言均在同一次运行中执行，仅依赖标准库。\n\n")
	b.WriteString("场景：集团邮箱域名由 3 个扩到 9 个。修正前最长后缀与验证状态处理缺失，导致约一半新用户被路由到错误 IdP；\n")
	b.WriteString("另有三位同名员工的联合建号与 IT 预置本地账号冲突，被临时放入本地账号。下表为修正后的实际行为。\n\n")

	b.WriteString("## 1. 每个邮箱的后缀命中、实体与首次建号结果\n\n")
	b.WriteString("| # | 邮箱（原始输入） | 规范化邮箱域 | 命中的路由域名后缀 | 最终实体 | 路由判定 | 首次建号结果 | 场景说明 |\n")
	b.WriteString("|---|------------------|--------------|--------------------|----------|----------|--------------|----------|\n")
	for i, row := range rows {
		matched := row.Decision.MatchedDomain
		if matched == "" {
			matched = "（无，回落默认）"
		}
		routeVerdict := "已验证后缀命中"
		if row.Decision.MatchedDomain == "" {
			routeVerdict = "回落默认实体"
		}
		b.WriteString(fmt.Sprintf("| %d | `%s` | `%s` | `%s` | `%s` | %s | %s | %s |\n",
			i+1, row.Case.Email, row.Decision.Domain, matched, row.Decision.EntityID,
			routeVerdict, outcomeText(row.Provision), row.Case.ScenarioNote))
	}

	b.WriteString("\n## 2. 回落到默认实体的邮箱（MatchedDomain 为空）\n\n")
	b.WriteString("| 邮箱 | 规范化邮箱域 | 回落实体 | 说明 |\n")
	b.WriteString("|------|--------------|----------|------|\n")
	for _, d := range fallback {
		note := "未登记任何已验证域名"
		if d.Email == "contractor@partner.org" {
			note = "回落默认 IdP 并在该实体首次建号"
		}
		b.WriteString(fmt.Sprintf("| `%s` | `%s` | `%s` | %s |\n", d.Email, d.Domain, d.EntityID, note))
	}

	b.WriteString("\n## 3. 首次联合建号被冲突拦下的账号名（ErrAccountConflict）\n\n")
	b.WriteString("| 被拦账号名 | 对应邮箱 | 正确路由实体 | 冲突原因 | 冲突后状态 |\n")
	b.WriteString("|------------|----------|--------------|----------|------------|\n")
	for _, name := range conflictNames {
		var email, entity, matched string
		for _, row := range rows {
			if row.Case.WantAccount == name && row.Case.WantOutcome == "conflict" {
				email = row.Case.Email
				entity = row.Decision.EntityID
				matched = row.Decision.MatchedDomain
				break
			}
		}
		b.WriteString(fmt.Sprintf("| `%s` | `%s` | `%s`（命中 `%s`） | 同名本地账号已由 IT 预置 | 本地账号保留且 `Local=true`；外部 subject 未绑定，账号表/归属表无残留；`Stats.Conflicts` 计入 1 |\n",
			name, email, entity, matched))
	}

	b.WriteString("\n## 4. 非法邮箱（Route 返回 ErrInvalidEmail，不计入路由）\n\n")
	for _, email := range invalidEmails {
		b.WriteString(fmt.Sprintf("- `%s`\n", email))
	}

	b.WriteString("\n## 5. 运行结束时的 Stats\n\n")
	b.WriteString("| Realms | Domains | Verified | Accounts | Routes（首次出表） | Provisions | Conflicts |\n")
	b.WriteString("|--------|---------|----------|----------|--------------------|------------|-----------|\n")
	b.WriteString(fmt.Sprintf("| %d | %d | %d | %d | %d | %d | %d |\n",
		stats.Realms, stats.Domains, stats.Verified, stats.Accounts, stats.Routes, stats.Provisions, stats.Conflicts))
	b.WriteString("\n注：`Routes` 为生成对照表时 16 次正式 `Route` 调用的计数；随后的重复稳定性校验与恢复比对调用未计入该次统计。\n")

	b.WriteString("\n## 6. 跨重启恢复校验（Snapshot → 新实例 Restore）\n\n")
	b.WriteString(fmt.Sprintf("- 快照版本 `1`；恢复后统计：Realms=%d Domains=%d Verified=%d Accounts=%d Provisions=%d Conflicts=%d。\n",
		restoredStats.Realms, restoredStats.Domains, restoredStats.Verified, restoredStats.Accounts, restoredStats.Provisions, restoredStats.Conflicts))
	b.WriteString("- 16 个邮箱在恢复实例上的 `Domain/MatchedDomain/EntityID` 与恢复前完全一致。\n")
	b.WriteString("- 10 个成功建号的 subject 归属与 3 个本地账号状态在恢复后保持一致；冲突失败的 subject 无归属残留。\n")

	b.WriteString("\n## 7. 程序化断言结果\n\n")
	for _, line := range checks {
		b.WriteString(line + "\n")
	}
	return b.String()
}

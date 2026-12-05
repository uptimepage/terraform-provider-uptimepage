package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/uptimepage/terraform-provider-uptimepage/internal/client"
)

const (
	groupUUID = "0b5c1a4e-6d2f-4c8a-9e3b-7f1d2a6c4e90"
	pageUUID  = "5e1f0c3a-8b7d-4e2a-a6c9-3d4b2f1e0a87"
)

func TestGroupToModel_ReadsBackInTheAttributeTheConfigUses(t *testing.T) {
	server := &client.Target{GroupName: strptr("example.com DNS"), GroupID: strptr(groupUUID)}
	cases := []struct {
		name             string
		prior            targetModel
		wantName, wantID string // "" = null
	}{
		{"by id", targetModel{GroupName: types.StringNull(), GroupID: types.StringValue(groupUUID)}, "", groupUUID},
		{"by name", targetModel{GroupName: types.StringValue("example.com DNS"), GroupID: types.StringNull()}, "example.com DNS", ""},
		{"import reads by name", targetModel{GroupName: types.StringNull(), GroupID: types.StringNull()}, "example.com DNS", ""},
		{"untrimmed name kept", targetModel{GroupName: types.StringValue(" example.com DNS "), GroupID: types.StringNull()}, " example.com DNS ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, id := groupToModel(tc.prior, server)
			if got := name.ValueString(); got != tc.wantName || name.IsNull() != (tc.wantName == "") {
				t.Errorf("group_name = %v, want %q", name, tc.wantName)
			}
			if got := id.ValueString(); got != tc.wantID || id.IsNull() != (tc.wantID == "") {
				t.Errorf("group_id = %v, want %q", id, tc.wantID)
			}
		})
	}
}

// A monitor managed by id that someone moved out of its group in the app
// must plan the move back.
func TestGroupToModel_ByIDSeesTheMonitorLeave(t *testing.T) {
	_, id := groupToModel(targetModel{GroupName: types.StringNull(), GroupID: types.StringValue(groupUUID)}, &client.Target{})
	if !id.IsNull() {
		t.Errorf("group_id = %v, want null", id)
	}
}

func TestTargetToUpdate_CarriesGroupID(t *testing.T) {
	m := targetModel{
		Name:      types.StringValue("ns"),
		Tags:      types.SetNull(types.StringType),
		GroupName: types.StringNull(),
		GroupID:   types.StringValue(groupUUID),
		Check:     checkModel{Type: types.StringValue(client.CheckTypeManual)},
	}
	out, d := m.toUpdate(context.Background(), m)
	if d.HasError() {
		t.Fatalf("toUpdate: %v", d)
	}
	if out.GroupID == nil || *out.GroupID != groupUUID || out.GroupName != nil {
		t.Errorf("group = id %v, name %v", out.GroupID, out.GroupName)
	}
}

// validateResourceConfig runs a resource config through the provider server's
// validation, attribute validators included.
func validateResourceConfig(t *testing.T, typeName string, objType tftypes.Object, raw tftypes.Value) []*tfprotov6.Diagnostic {
	t.Helper()
	srv, err := testAccProtoV6["uptimepage"]()
	if err != nil {
		t.Fatalf("build server: %v", err)
	}
	cfg, err := tfprotov6.NewDynamicValue(objType, raw)
	if err != nil {
		t.Fatalf("dynamic value: %v", err)
	}
	resp, err := srv.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: typeName,
		Config:   &cfg,
	})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}
	return resp.Diagnostics
}

func manualTargetConfig(objType tftypes.Object, groupName, groupID tftypes.Value) tftypes.Value {
	attrs := nullAttrs(objType)
	attrs["name"] = tftypes.NewValue(tftypes.String, "ns")
	attrs["interval"] = tftypes.NewValue(tftypes.Number, 60)
	checkType := objType.AttributeTypes["check"].(tftypes.Object)
	check := nullAttrs(checkType)
	check["type"] = tftypes.NewValue(tftypes.String, client.CheckTypeManual)
	attrs["check"] = tftypes.NewValue(checkType, check)
	attrs["group_name"] = groupName
	attrs["group_id"] = groupID
	return tftypes.NewValue(objType, attrs)
}

func TestTargetConfig_GroupIDConflictsWithGroupName(t *testing.T) {
	_, objType := resourceSchema(t, newTargetResource())
	name := tftypes.NewValue(tftypes.String, "dns")
	id := tftypes.NewValue(tftypes.String, groupUUID)
	none := tftypes.NewValue(tftypes.String, nil)

	diags := validateResourceConfig(t, "uptimepage_target", objType, manualTargetConfig(objType, name, id))
	if !hasErrorContaining(diags, "group_name") {
		t.Errorf("both set: want a conflict naming group_name, got %v", diags)
	}
	for label, raw := range map[string]tftypes.Value{
		"by name": manualTargetConfig(objType, name, none),
		"by id":   manualTargetConfig(objType, none, id),
	} {
		if diags := validateResourceConfig(t, "uptimepage_target", objType, raw); hasError(diags) {
			t.Errorf("%s: unexpected diagnostics %v", label, diags)
		}
	}
}

func hasError(diags []*tfprotov6.Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

func hasErrorContaining(diags []*tfprotov6.Diagnostic, s string) bool {
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError && strings.Contains(d.Summary+d.Detail, s) {
			return true
		}
	}
	return false
}

func TestMonitorGroupModel_RoundTrip(t *testing.T) {
	ctx := context.Background()
	tags, _ := types.SetValueFrom(ctx, types.StringType, []string{"dns", "p0"})
	plan := monitorGroupModel{
		Name:                 types.StringValue("example.com DNS "),
		AlertAsOne:           types.BoolValue(true),
		DownRule:             types.StringValue(client.DownRuleAll),
		DownCount:            types.Int64Value(3),
		BelowRuleNotice:      types.BoolValue(false),
		Alerts:               []alertModel{{ChannelID: types.StringValue("c1")}},
		RenotifyIntervalSecs: types.Int64Value(1800),
		AlertAgain:           types.BoolValue(false),
		Tags:                 tags,
	}
	in, d := plan.toInput(ctx, plan)
	if d.HasError() {
		t.Fatalf("toInput: %v", d)
	}
	if !in.AlertAsOne || in.AlertAgain || in.RenotifyIntervalSecs != 1800 || len(in.Alerts) != 1 || len(in.Tags) != 2 {
		t.Errorf("toInput = %+v", in)
	}
	if in.DownRule == nil || *in.DownRule != client.DownRuleAll || in.DownCount == nil || *in.DownCount != 3 ||
		in.BelowRuleNotice == nil || *in.BelowRuleNotice {
		t.Errorf("toInput rule = %v, %v, %v", in.DownRule, in.DownCount, in.BelowRuleNotice)
	}

	got, d := monitorGroupToModel(ctx, plan, &client.MonitorGroup{
		ID: groupUUID, Name: "example.com DNS", AlertAsOne: true,
		DownRule: client.DownRuleAll, DownCount: 3, BelowRuleNotice: new(false),
		Alerts: in.Alerts, RenotifyIntervalSecs: 1800, Tags: in.Tags,
	})
	if d.HasError() {
		t.Fatalf("monitorGroupToModel: %v", d)
	}
	if got.DownRule.ValueString() != client.DownRuleAll || got.DownCount.ValueInt64() != 3 ||
		got.BelowRuleNotice.IsNull() || got.BelowRuleNotice.ValueBool() {
		t.Errorf("read back rule = %v, %v, %v", got.DownRule, got.DownCount, got.BelowRuleNotice)
	}
	if got.Name.ValueString() != "example.com DNS " {
		t.Errorf("name = %q, want the user's spelling kept", got.Name.ValueString())
	}
	if !got.Tags.Equal(tags) || len(got.Alerts) != 1 || got.ID.ValueString() != groupUUID {
		t.Errorf("read back = %+v", got)
	}

	renamed, _ := monitorGroupToModel(ctx, plan, &client.MonitorGroup{ID: groupUUID, Name: "renamed in the app", Tags: []string{}})
	if renamed.Name.ValueString() != "renamed in the app" {
		t.Errorf("a rename in the app must show as drift, got %q", renamed.Name.ValueString())
	}
	if renamed.Alerts == nil || renamed.Tags.IsNull() {
		t.Errorf("empty read-back must be empty, not null: %+v", renamed)
	}
}

func groupConfig(objType tftypes.Object, set map[string]tftypes.Value) tftypes.Value {
	attrs := nullAttrs(objType)
	attrs["name"] = tftypes.NewValue(tftypes.String, "dns")
	for name, v := range set {
		attrs[name] = v
	}
	return tftypes.NewValue(objType, attrs)
}

func TestMonitorGroupConfig_RefusesARuleTheAPIWould(t *testing.T) {
	_, objType := resourceSchema(t, newMonitorGroupResource())
	for label, tc := range map[string]struct {
		attr    string
		value   tftypes.Value
		wantErr bool
	}{
		"all":            {"down_rule", tftypes.NewValue(tftypes.String, "all"), false},
		"count":          {"down_rule", tftypes.NewValue(tftypes.String, "count"), false},
		"unknown rule":   {"down_rule", tftypes.NewValue(tftypes.String, "any"), true},
		"one member":     {"down_count", tftypes.NewValue(tftypes.Number, 1), false},
		"the most":       {"down_count", tftypes.NewValue(tftypes.Number, 1000), false},
		"no member":      {"down_count", tftypes.NewValue(tftypes.Number, 0), true},
		"above the most": {"down_count", tftypes.NewValue(tftypes.Number, 1001), true},
	} {
		raw := groupConfig(objType, map[string]tftypes.Value{tc.attr: tc.value})
		diags := validateResourceConfig(t, "uptimepage_monitor_group", objType, raw)
		if hasErrorContaining(diags, tc.attr) != tc.wantErr {
			t.Errorf("%s: error = %v, want %v", label, diags, tc.wantErr)
		}
	}
}

// An unset or still unknown rule stays off the wire, which a create reads as
// the default and an update as "keep the group's rule".
func TestMonitorGroupToInput_OmitsAnUndecidedRule(t *testing.T) {
	ctx := context.Background()
	for label, m := range map[string]monitorGroupModel{
		"unset":   {Name: types.StringValue("dns"), DownRule: types.StringNull(), DownCount: types.Int64Null(), BelowRuleNotice: types.BoolNull()},
		"unknown": {Name: types.StringValue("dns"), DownRule: types.StringUnknown(), DownCount: types.Int64Unknown(), BelowRuleNotice: types.BoolUnknown()},
	} {
		in, d := m.toInput(ctx, m)
		if d.HasError() {
			t.Fatalf("%s: toInput: %v", label, d)
		}
		if in.DownRule != nil || in.DownCount != nil || in.BelowRuleNotice != nil {
			t.Errorf("%s: rule = %v, %v, %v, want none sent", label, in.DownRule, in.DownCount, in.BelowRuleNotice)
		}
	}
}

// A server that predates the rule answers without it. That reads as unset,
// not as an empty rule a later plan would try to change.
func TestMonitorGroupToModel_AServerWithoutTheRuleReadsAsUnset(t *testing.T) {
	got, d := monitorGroupToModel(context.Background(), monitorGroupModel{}, &client.MonitorGroup{ID: groupUUID, Name: "dns"})
	if d.HasError() {
		t.Fatalf("monitorGroupToModel: %v", d)
	}
	if !got.DownRule.IsNull() || !got.DownCount.IsNull() || !got.BelowRuleNotice.IsNull() {
		t.Errorf("rule = %v, %v, %v, want null", got.DownRule, got.DownCount, got.BelowRuleNotice)
	}
}

type fakeGroupAPI struct {
	monitorGroupAPI
	updated *client.MonitorGroupInput
	answer  client.MonitorGroup
}

func (f *fakeGroupAPI) UpdateGroup(_ context.Context, _ string, in client.MonitorGroupInput) (*client.MonitorGroup, error) {
	f.updated = &in
	return &f.answer, nil
}

func ruleAttrs(rule any, count any, notice any) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"down_rule":         tftypes.NewValue(tftypes.String, rule),
		"down_count":        tftypes.NewValue(tftypes.Number, count),
		"below_rule_notice": tftypes.NewValue(tftypes.Bool, notice),
	}
}

func updateGroup(t *testing.T, api *fakeGroupAPI, config, plan map[string]tftypes.Value) monitorGroupModel {
	t.Helper()
	ctx := context.Background()
	r := &monitorGroupResource{api: api}
	sch, objType := resourceSchema(t, r)
	resp := &resource.UpdateResponse{State: tfsdk.State{Raw: groupConfig(objType, nil), Schema: sch}}
	r.Update(ctx, resource.UpdateRequest{
		Config: tfsdk.Config{Raw: groupConfig(objType, config), Schema: sch},
		Plan:   tfsdk.Plan{Raw: groupConfig(objType, plan), Schema: sch},
	}, resp)
	var got monitorGroupModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if resp.Diagnostics.HasError() {
		t.Fatalf("update: %v", resp.Diagnostics)
	}
	return got
}

// The plan of a group whose config names no rule carries the rule last read.
// A rule changed in the app since must come through the apply: nothing is
// sent, and state keeps the planned rule until the next read.
func TestMonitorGroupUpdate_DoesNotSendARuleTheConfigLeavesOut(t *testing.T) {
	api := &fakeGroupAPI{answer: client.MonitorGroup{
		ID: groupUUID, Name: "dns", DownRule: client.DownRuleAll, DownCount: 3, BelowRuleNotice: new(false),
	}}
	got := updateGroup(t, api, nil, ruleAttrs(client.DownRuleCount, 1, true))
	if api.updated == nil || api.updated.DownRule != nil || api.updated.DownCount != nil || api.updated.BelowRuleNotice != nil {
		t.Errorf("sent = %+v, want no rule", api.updated)
	}
	if got.DownRule.ValueString() != client.DownRuleCount || got.DownCount.ValueInt64() != 1 || !got.BelowRuleNotice.ValueBool() {
		t.Errorf("state = %v, %v, %v, want the planned count, 1, true", got.DownRule, got.DownCount, got.BelowRuleNotice)
	}
}

func TestMonitorGroupUpdate_SendsTheRuleTheConfigNames(t *testing.T) {
	api := &fakeGroupAPI{answer: client.MonitorGroup{
		ID: groupUUID, Name: "dns", DownRule: client.DownRuleAll, DownCount: 1, BelowRuleNotice: new(true),
	}}
	config := map[string]tftypes.Value{"down_rule": tftypes.NewValue(tftypes.String, client.DownRuleAll)}
	got := updateGroup(t, api, config, ruleAttrs(client.DownRuleAll, 1, true))
	if api.updated == nil || api.updated.DownRule == nil || *api.updated.DownRule != client.DownRuleAll ||
		api.updated.DownCount != nil || api.updated.BelowRuleNotice != nil {
		t.Errorf("sent = %+v, want down_rule alone", api.updated)
	}
	if got.DownRule.ValueString() != client.DownRuleAll {
		t.Errorf("state = %v", got.DownRule)
	}
}

// State from a provider without the rule, applied with no refresh, plans the
// rule unknown. State then takes what the server answers.
func TestMonitorGroupUpdate_AnUnknownRuleTakesTheServersAnswer(t *testing.T) {
	api := &fakeGroupAPI{answer: client.MonitorGroup{
		ID: groupUUID, Name: "dns", DownRule: client.DownRuleAll, DownCount: 3, BelowRuleNotice: new(false),
	}}
	got := updateGroup(t, api, nil, ruleAttrs(tftypes.UnknownValue, tftypes.UnknownValue, tftypes.UnknownValue))
	if got.DownRule.ValueString() != client.DownRuleAll || got.DownCount.ValueInt64() != 3 ||
		got.BelowRuleNotice.IsNull() || got.BelowRuleNotice.ValueBool() {
		t.Errorf("state = %v, %v, %v, want the server's all, 3, false", got.DownRule, got.DownCount, got.BelowRuleNotice)
	}
}

// A config that never names the rule plans the group's current one, so a rule
// set in the app survives the next apply.
func TestMonitorGroupRule_OmittedConfigKeepsTheGroupsRule(t *testing.T) {
	sch, objType := resourceSchema(t, newMonitorGroupResource())
	state, plan := tfsdk.State{Raw: rawNull(objType)}, tfsdk.Plan{Raw: rawNull(objType)}

	rule := planString(t, sch, path.Root("down_rule"), planmodifier.StringRequest{
		State: state, Plan: plan,
		ConfigValue: types.StringNull(), StateValue: types.StringValue(client.DownRuleAll), PlanValue: types.StringUnknown(),
	})
	count := planInt64(t, sch, path.Root("down_count"), planmodifier.Int64Request{
		State: state, Plan: plan,
		ConfigValue: types.Int64Null(), StateValue: types.Int64Value(3), PlanValue: types.Int64Unknown(),
	})
	notice := planBool(t, sch, path.Root("below_rule_notice"), planmodifier.BoolRequest{
		State: state, Plan: plan,
		ConfigValue: types.BoolNull(), StateValue: types.BoolValue(false), PlanValue: types.BoolUnknown(),
	})
	if rule.PlanValue.ValueString() != client.DownRuleAll || count.PlanValue.ValueInt64() != 3 ||
		notice.PlanValue.IsUnknown() || notice.PlanValue.ValueBool() {
		t.Errorf("plan = %v, %v, %v, want the group's all, 3, false", rule.PlanValue, count.PlanValue, notice.PlanValue)
	}
}

// State written by a provider without the rule holds null. Planning that null
// would contradict the rule the server answers.
func TestMonitorGroupRule_NullPriorStaysUnknown(t *testing.T) {
	sch, objType := resourceSchema(t, newMonitorGroupResource())
	state, plan := tfsdk.State{Raw: rawNull(objType)}, tfsdk.Plan{Raw: rawNull(objType)}

	rule := planString(t, sch, path.Root("down_rule"), planmodifier.StringRequest{
		State: state, Plan: plan,
		ConfigValue: types.StringNull(), StateValue: types.StringNull(), PlanValue: types.StringUnknown(),
	})
	count := planInt64(t, sch, path.Root("down_count"), planmodifier.Int64Request{
		State: state, Plan: plan,
		ConfigValue: types.Int64Null(), StateValue: types.Int64Null(), PlanValue: types.Int64Unknown(),
	})
	notice := planBool(t, sch, path.Root("below_rule_notice"), planmodifier.BoolRequest{
		State: state, Plan: plan,
		ConfigValue: types.BoolNull(), StateValue: types.BoolNull(), PlanValue: types.BoolUnknown(),
	})
	if !rule.PlanValue.IsUnknown() || !count.PlanValue.IsUnknown() || !notice.PlanValue.IsUnknown() {
		t.Errorf("plan = %v, %v, %v, want unknown", rule.PlanValue, count.PlanValue, notice.PlanValue)
	}
}

type fakeGroupListAPI struct{ groups []client.MonitorGroup }

func (f fakeGroupListAPI) ListGroups(context.Context) ([]client.MonitorGroup, error) {
	return f.groups, nil
}

func readMonitorGroupDataSource(t *testing.T, api monitorGroupListAPI, name string) (monitorGroupDataModel, *datasource.ReadResponse) {
	t.Helper()
	ctx := context.Background()
	d := &monitorGroupDataSource{api: api}
	var sresp datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &sresp)
	objType := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	attrs := nullAttrs(objType)
	attrs["name"] = tftypes.NewValue(tftypes.String, name)
	resp := &datasource.ReadResponse{State: tfsdk.State{Raw: tftypes.NewValue(objType, nil), Schema: sresp.Schema}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Raw: tftypes.NewValue(objType, attrs), Schema: sresp.Schema}}, resp)
	var out monitorGroupDataModel
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Get(ctx, &out)...)
	}
	return out, resp
}

func TestMonitorGroupDataSource_FindsByName(t *testing.T) {
	api := fakeGroupListAPI{groups: []client.MonitorGroup{
		{ID: "11111111-1111-1111-1111-111111111111", Name: "example.com DNS x"},
		{ID: groupUUID, Name: "example.com DNS", AlertAsOne: true, MemberCount: 14, Tags: []string{"dns"},
			DownRule: client.DownRuleCount, DownCount: 2, BelowRuleNotice: new(true)},
	}}
	got, resp := readMonitorGroupDataSource(t, api, " example.com DNS")
	if resp.Diagnostics.HasError() {
		t.Fatalf("read: %v", resp.Diagnostics)
	}
	if got.ID.ValueString() != groupUUID || !got.AlertAsOne.ValueBool() || got.MemberCount.ValueInt64() != 14 {
		t.Errorf("read = %+v", got)
	}
	if got.Name.ValueString() != " example.com DNS" {
		t.Errorf("name = %q, want the config's value", got.Name.ValueString())
	}
	if got.DownRule.ValueString() != client.DownRuleCount || got.DownCount.ValueInt64() != 2 || !got.BelowRuleNotice.ValueBool() {
		t.Errorf("rule = %+v", got)
	}

	older, resp := readMonitorGroupDataSource(t, fakeGroupListAPI{groups: []client.MonitorGroup{{ID: groupUUID, Name: "dns"}}}, "dns")
	if resp.Diagnostics.HasError() {
		t.Fatalf("read: %v", resp.Diagnostics)
	}
	if !older.DownRule.IsNull() || !older.DownCount.IsNull() || !older.BelowRuleNotice.IsNull() {
		t.Errorf("a server without the rule: %+v, want null", older)
	}
}

func TestMonitorGroupDataSource_NamesAMissingGroup(t *testing.T) {
	_, resp := readMonitorGroupDataSource(t, fakeGroupListAPI{}, "nope")
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), `"nope"`) {
		t.Errorf("want a not-found error naming the group, got %v", resp.Diagnostics)
	}
}

func TestSectionToModel_KeepsTheHeadingSpelling(t *testing.T) {
	prior := statusPageSectionModel{PageID: types.StringValue("p1"), Heading: types.StringValue(" DNS ")}
	got := sectionToModel(prior, &client.StatusPageSection{ID: "s1", GroupID: groupUUID, Heading: strptr("DNS"), MemberDisplay: client.MemberDisplayHidden})
	if got.Heading.ValueString() != " DNS " || got.PageID.ValueString() != "p1" || got.GroupID.ValueString() != groupUUID {
		t.Errorf("read = %+v", got)
	}
	if got.MemberDisplay.ValueString() != client.MemberDisplayHidden {
		t.Errorf("member_display = %v, want what the page stores", got.MemberDisplay)
	}
	imported := sectionToModel(statusPageSectionModel{PageID: types.StringValue("p1"), Heading: types.StringNull()},
		&client.StatusPageSection{ID: "s1", GroupID: groupUUID})
	if !imported.Heading.IsNull() {
		t.Errorf("heading = %v, want null for the group's name", imported.Heading)
	}
	if !imported.MemberDisplay.IsNull() {
		t.Errorf("member_display = %v, want null from a server without the setting", imported.MemberDisplay)
	}
}

type fakeSectionAPI struct {
	sectionAPI
	created *client.NewStatusPageSection
	updated *client.StatusPageSectionUpdate
	// What the server stores for a section it is asked to make.
	stored string
}

func (f *fakeSectionAPI) CreateSection(_ context.Context, _ string, in client.NewStatusPageSection) (*client.StatusPageSection, error) {
	f.created = &in
	return &client.StatusPageSection{ID: "s1", GroupID: in.GroupID, MemberDisplay: f.stored}, nil
}

func (f *fakeSectionAPI) UpdateSection(_ context.Context, _, _ string, in client.StatusPageSectionUpdate) error {
	f.updated = &in
	return nil
}

// sectionRaw is a section's config: the page, the group and the member
// display, which can be nil for one the config leaves out.
func sectionRaw(objType tftypes.Object, display any) tftypes.Value {
	attrs := nullAttrs(objType)
	attrs["status_page_id"] = tftypes.NewValue(tftypes.String, pageUUID)
	attrs["group_id"] = tftypes.NewValue(tftypes.String, groupUUID)
	attrs["member_display"] = tftypes.NewValue(tftypes.String, display)
	return tftypes.NewValue(objType, attrs)
}

func createSection(t *testing.T, api *fakeSectionAPI, display any) statusPageSectionModel {
	t.Helper()
	ctx := context.Background()
	r := &statusPageSectionResource{api: api}
	sch, objType := resourceSchema(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Raw: tftypes.NewValue(objType, nil), Schema: sch}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Raw: sectionRaw(objType, display), Schema: sch}}, resp)
	var got statusPageSectionModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if resp.Diagnostics.HasError() {
		t.Fatalf("create: %v", resp.Diagnostics)
	}
	return got
}

func TestSectionCreate_SendsTheMemberDisplay(t *testing.T) {
	api := &fakeSectionAPI{stored: client.MemberDisplayHidden}
	got := createSection(t, api, client.MemberDisplayHidden)
	if api.created == nil || api.created.MemberDisplay != client.MemberDisplayHidden {
		t.Errorf("sent = %+v", api.created)
	}
	if got.MemberDisplay.ValueString() != client.MemberDisplayHidden {
		t.Errorf("state = %+v", got)
	}
}

// A config that names no member display sends none, and state takes what the
// server gave the new section.
func TestSectionCreate_LeavesAnUnsetMemberDisplayToTheServer(t *testing.T) {
	api := &fakeSectionAPI{stored: client.MemberDisplayShown}
	got := createSection(t, api, tftypes.UnknownValue)
	if api.created == nil || api.created.MemberDisplay != "" {
		t.Errorf("sent = %+v, want no member display", api.created)
	}
	if got.MemberDisplay.ValueString() != client.MemberDisplayShown {
		t.Errorf("state = %+v", got)
	}
}

// updateSection applies a plan whose member display is planned over a config
// that names configured, nil for none.
func updateSection(t *testing.T, api *fakeSectionAPI, configured, planned any) statusPageSectionModel {
	t.Helper()
	ctx := context.Background()
	r := &statusPageSectionResource{api: api}
	sch, objType := resourceSchema(t, r)
	resp := &resource.UpdateResponse{State: tfsdk.State{Raw: sectionRaw(objType, nil), Schema: sch}}
	r.Update(ctx, resource.UpdateRequest{
		Config: tfsdk.Config{Raw: sectionRaw(objType, configured), Schema: sch},
		Plan:   tfsdk.Plan{Raw: sectionRaw(objType, planned), Schema: sch},
	}, resp)
	var got statusPageSectionModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if resp.Diagnostics.HasError() {
		t.Fatalf("update: %v", resp.Diagnostics)
	}
	return got
}

func TestSectionUpdate_SendsTheMemberDisplayTheConfigNames(t *testing.T) {
	api := &fakeSectionAPI{}
	got := updateSection(t, api, client.MemberDisplayHidden, client.MemberDisplayHidden)
	if api.updated == nil || api.updated.MemberDisplay != client.MemberDisplayHidden || api.updated.Heading != nil {
		t.Errorf("sent = %+v", api.updated)
	}
	if got.MemberDisplay.ValueString() != client.MemberDisplayHidden {
		t.Errorf("state = %+v", got)
	}
}

// The plan of a section whose config names no member display carries the one
// last read. Sending it could name members hidden in the page editor since.
func TestSectionUpdate_DoesNotSendAMemberDisplayTheConfigLeavesOut(t *testing.T) {
	api := &fakeSectionAPI{}
	got := updateSection(t, api, nil, client.MemberDisplayShown)
	if api.updated == nil || api.updated.MemberDisplay != "" {
		t.Errorf("sent = %+v, want no member display", api.updated)
	}
	if got.MemberDisplay.ValueString() != client.MemberDisplayShown {
		t.Errorf("state = %+v, want the planned value", got)
	}
}

// Against a server that predates the setting the plan never learns a member
// display, and state must not be left unknown.
func TestSectionUpdate_AnUnknownMemberDisplayBecomesUnset(t *testing.T) {
	got := updateSection(t, &fakeSectionAPI{}, nil, tftypes.UnknownValue)
	if !got.MemberDisplay.IsNull() {
		t.Errorf("member_display = %v, want null", got.MemberDisplay)
	}
}

func TestSectionConfig_RefusesAnUnknownMemberDisplay(t *testing.T) {
	_, objType := resourceSchema(t, newStatusPageSectionResource())
	for display, wantErr := range map[string]bool{"shown": false, "collapsed": false, "hidden": false, "folded": true} {
		diags := validateResourceConfig(t, "uptimepage_status_page_section", objType, sectionRaw(objType, display))
		if hasError(diags) != wantErr {
			t.Errorf("%s: error = %v, want %v", display, diags, wantErr)
		}
	}
}

// A config that never names the member display plans the section's current
// one, so members hidden in the page editor stay hidden through an apply.
func TestSectionMemberDisplay_OmittedConfigKeepsThePagesChoice(t *testing.T) {
	sch, objType := resourceSchema(t, newStatusPageSectionResource())
	resp := planString(t, sch, path.Root("member_display"), planmodifier.StringRequest{
		State:       tfsdk.State{Raw: rawNull(objType)},
		Plan:        tfsdk.Plan{Raw: rawNull(objType)},
		ConfigValue: types.StringNull(),
		StateValue:  types.StringValue(client.MemberDisplayHidden),
		PlanValue:   types.StringUnknown(),
	})
	if resp.PlanValue.ValueString() != client.MemberDisplayHidden {
		t.Errorf("plan = %v, want the page's hidden", resp.PlanValue)
	}
}

// State written by a provider without the attribute holds null. Planning that
// null would contradict the member display the server answers.
func TestSectionMemberDisplay_NullPriorStaysUnknown(t *testing.T) {
	sch, objType := resourceSchema(t, newStatusPageSectionResource())
	resp := planString(t, sch, path.Root("member_display"), planmodifier.StringRequest{
		State:       tfsdk.State{Raw: rawNull(objType)},
		Plan:        tfsdk.Plan{Raw: rawNull(objType)},
		ConfigValue: types.StringNull(),
		StateValue:  types.StringNull(),
		PlanValue:   types.StringUnknown(),
	})
	if !resp.PlanValue.IsUnknown() {
		t.Errorf("plan = %v, want unknown", resp.PlanValue)
	}
}

func TestSectionImport_TakesPageColonSection(t *testing.T) {
	ctx := context.Background()
	r := newStatusPageSectionResource()
	sch, objType := resourceSchema(t, r)
	for id, wantErr := range map[string]bool{"p1:s1": false, "p1/s1": true, ":s1": true, "p1:": true} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Raw: tftypes.NewValue(objType, nil), Schema: sch}}
		r.(resource.ResourceWithImportState).ImportState(ctx, resource.ImportStateRequest{ID: id}, resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%q: error = %v, want %v", id, resp.Diagnostics, wantErr)
			continue
		}
		if wantErr {
			continue
		}
		var got statusPageSectionModel
		resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
		if got.PageID.ValueString() != "p1" || got.ID.ValueString() != "s1" {
			t.Errorf("%q: state = %+v", id, got)
		}
	}
}

// fakeComponentAPI is one page's components; errors are keyed by method.
type fakeComponentAPI struct {
	rows    []client.StatusPageComponent
	errs    map[string]error
	updated *client.StatusPageComponentUpdate
}

func (f *fakeComponentAPI) AddComponent(context.Context, string, client.NewStatusPageComponent) error {
	return f.errs["add"]
}

func (f *fakeComponentAPI) ListComponents(context.Context, string) ([]client.StatusPageComponent, error) {
	return f.rows, f.errs["list"]
}

func (f *fakeComponentAPI) UpdateComponent(_ context.Context, _, _ string, in client.StatusPageComponentUpdate) error {
	f.updated = &in
	return f.errs["update"]
}

func (f *fakeComponentAPI) RemoveComponent(context.Context, string, string) error {
	return f.errs["remove"]
}

var alreadyOnPage = &client.APIError{Status: 409, Code: client.CodeComponentAlreadyOnPage}

func componentPlan() statusPageComponentModel {
	return statusPageComponentModel{
		PageID:     types.StringValue("p1"),
		TargetID:   types.StringValue("t1"),
		PublicName: types.StringValue("Nameservers"),
		SortOrder:  types.Int64Value(2),
	}
}

func TestComponentAdd_AdoptsTheRowASectionMade(t *testing.T) {
	api := &fakeComponentAPI{
		rows: []client.StatusPageComponent{{TargetID: "t1", SectionID: strptr("s1")}},
		errs: map[string]error{"add": alreadyOnPage},
	}
	r := &statusPageComponentResource{api: api}
	if err := r.add(context.Background(), "p1", componentPlan()); err != nil {
		t.Fatalf("add: %v", err)
	}
	if api.updated == nil || api.updated.PublicName == nil || *api.updated.PublicName != "Nameservers" ||
		api.updated.SortOrder == nil || *api.updated.SortOrder != 2 {
		t.Errorf("settings not applied to the adopted row: %+v", api.updated)
	}
}

// A section puts its members in order; adopting one only to name it must not
// move it.
func TestComponentAdd_AdoptionKeepsTheSectionsOrder(t *testing.T) {
	api := &fakeComponentAPI{
		rows: []client.StatusPageComponent{{TargetID: "t1", SectionID: strptr("s1"), SortOrder: 4}},
		errs: map[string]error{"add": alreadyOnPage},
	}
	plan := componentPlan()
	plan.SortOrder = types.Int64Unknown()
	if err := (&statusPageComponentResource{api: api}).add(context.Background(), "p1", plan); err != nil {
		t.Fatalf("add: %v", err)
	}
	if api.updated == nil || api.updated.SortOrder != nil {
		t.Errorf("sort_order sent on adopt: %+v", api.updated)
	}
}

func TestComponentAdd_SurfacesAFailedRead(t *testing.T) {
	broken := &client.APIError{Status: 502, Code: "UNKNOWN"}
	api := &fakeComponentAPI{errs: map[string]error{"add": alreadyOnPage, "list": broken}}
	if err := (&statusPageComponentResource{api: api}).add(context.Background(), "p1", componentPlan()); err != broken {
		t.Errorf("err = %v, want the list failure", err)
	}
}

func TestTagValidator_RefusesWhatTheAPIWouldTrim(t *testing.T) {
	for tag, ok := range map[string]bool{"dns": true, "eu west": true, " dns": false, "dns ": false, "": false, "\u00a0dns": false} {
		var resp validator.StringResponse
		trimmedValidator{}.ValidateString(context.Background(),
			validator.StringRequest{Path: path.Root("tags"), ConfigValue: types.StringValue(tag)}, &resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("%q: error = %v, want ok = %v", tag, resp.Diagnostics, ok)
		}
	}
}

// A row someone curated by hand is not the section's to hand over, so the
// conflict stands.
func TestComponentAdd_LeavesAHandRowsConflict(t *testing.T) {
	api := &fakeComponentAPI{
		rows: []client.StatusPageComponent{{TargetID: "t1"}},
		errs: map[string]error{"add": alreadyOnPage},
	}
	r := &statusPageComponentResource{api: api}
	if err := r.add(context.Background(), "p1", componentPlan()); !client.HasCode(err, client.CodeComponentAlreadyOnPage) {
		t.Errorf("err = %v, want the conflict", err)
	}
	if api.updated != nil {
		t.Errorf("a hand row was overwritten: %+v", api.updated)
	}
}

func TestComponentRemove_ResetsASectionMember(t *testing.T) {
	api := &fakeComponentAPI{errs: map[string]error{"remove": &client.APIError{Status: 409, Code: client.CodeSectionMember}}}
	r := &statusPageComponentResource{api: api}
	if err := r.remove(context.Background(), "p1", "t1"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if u := api.updated; u == nil || u.PublicName != nil || u.PublicDescription != nil || u.PublicGroup != nil || u.SortOrder != nil {
		t.Errorf("section member not reset to an empty update: %+v", u)
	}

	gone := &fakeComponentAPI{errs: map[string]error{"remove": &client.APIError{Status: 404, Code: "COMPONENT_NOT_FOUND"}}}
	if err := (&statusPageComponentResource{api: gone}).remove(context.Background(), "p1", "t1"); err != nil || gone.updated != nil {
		t.Errorf("a component already gone: err %v, updated %+v", err, gone.updated)
	}
}

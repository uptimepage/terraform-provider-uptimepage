package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/uptimepage/terraform-provider-uptimepage/internal/client"
)

// monitorGroupModel is the tfsdk view of an uptimepage_monitor_group.
type monitorGroupModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	AlertAsOne           types.Bool   `tfsdk:"alert_as_one"`
	DownRule             types.String `tfsdk:"down_rule"`
	DownCount            types.Int64  `tfsdk:"down_count"`
	BelowRuleNotice      types.Bool   `tfsdk:"below_rule_notice"`
	Alerts               []alertModel `tfsdk:"alerts"`
	RenotifyIntervalSecs types.Int64  `tfsdk:"renotify_interval_secs"`
	AlertAgain           types.Bool   `tfsdk:"alert_again"`
	Tags                 types.Set    `tfsdk:"tags"`
}

// toInput takes the rule from rule, not from m. On an update that is the
// configuration: the plan carries the rule last read for a group whose config
// names none, and sending that would undo a change made in the app since.
func (m monitorGroupModel) toInput(ctx context.Context, rule monitorGroupModel) (client.MonitorGroupInput, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := client.MonitorGroupInput{
		Name:                 m.Name.ValueString(),
		AlertAsOne:           m.AlertAsOne.ValueBool(),
		DownRule:             optString(rule.DownRule),
		DownCount:            optDownCount(rule.DownCount),
		BelowRuleNotice:      optBool(rule.BelowRuleNotice),
		Alerts:               alertsToWire(m.Alerts),
		RenotifyIntervalSecs: uint32(m.RenotifyIntervalSecs.ValueInt64()),
		AlertAgain:           m.AlertAgain.ValueBool(),
		Tags:                 setStrings(ctx, m.Tags, &diags),
	}
	return out, diags
}

// monitorGroupToModel maps a read group into the model. The API trims the
// name, so the user's spelling is kept when it names the same group.
func monitorGroupToModel(ctx context.Context, prior monitorGroupModel, g *client.MonitorGroup) (monitorGroupModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := monitorGroupModel{
		ID:                   types.StringValue(g.ID),
		Name:                 keepReq(prior.Name, g.Name, false),
		AlertAsOne:           types.BoolValue(g.AlertAsOne),
		DownRule:             optStringOrNull(g.DownRule),
		DownCount:            downCountFromWire(g.DownCount),
		BelowRuleNotice:      fromOptBool(g.BelowRuleNotice),
		Alerts:               alertsToModel(g.Alerts),
		RenotifyIntervalSecs: types.Int64Value(int64(g.RenotifyIntervalSecs)),
		AlertAgain:           types.BoolValue(g.AlertAgain),
		Tags:                 stringsToSet(ctx, g.Tags, &diags),
	}
	return out, diags
}

// keepPlannedRule holds the rule to what the plan said, where it said
// anything. A rule the configuration leaves out is not sent, so the answer to
// an update can carry a change made in the app after the plan was drawn; the
// next read picks that up.
func (m *monitorGroupModel) keepPlannedRule(plan monitorGroupModel) {
	if !plan.DownRule.IsUnknown() {
		m.DownRule = plan.DownRule
	}
	if !plan.DownCount.IsUnknown() {
		m.DownCount = plan.DownCount
	}
	if !plan.BelowRuleNotice.IsUnknown() {
		m.BelowRuleNotice = plan.BelowRuleNotice
	}
}

func optDownCount(n types.Int64) *uint32 {
	if n.IsNull() || n.IsUnknown() {
		return nil
	}
	return new(uint32(n.ValueInt64()))
}

// downCountFromWire reads the 0 no rule can hold, which a server that predates
// the rule leaves, as unset.
func downCountFromWire(n uint32) types.Int64 {
	if n == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(int64(n))
}

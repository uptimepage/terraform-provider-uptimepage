package provider

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/uptimepage/terraform-provider-uptimepage/internal/client"
)

// A group alerting as one, a monitor joining it by id, the group shown on a
// page as a section, and a component that adopts the member's row. %[1]t is
// alert_as_one, %[2]q the section heading, %[3]q the group's rule and %[4]q how
// the section shows its members.
const testAccMonitorGroupSection = `
resource "uptimepage_monitor_group" "g" {
  name              = "acc-group"
  alert_as_one      = %[1]t
  tags              = ["acc"]
  down_rule         = %[3]q
  down_count        = 2
  below_rule_notice = false
}

resource "uptimepage_target" "m" {
  name     = "acc-group-member"
  interval = 60
  tags     = ["own"]
  group_id = uptimepage_monitor_group.g.id
  check    = { type = "manual" }
}

resource "uptimepage_status_page" "p" {
  slug = "acc-group-page"
  name = "acc group page"
}

resource "uptimepage_status_page_section" "s" {
  status_page_id = uptimepage_status_page.p.id
  group_id       = uptimepage_monitor_group.g.id
  heading        = %[2]q
  member_display = %[4]q
}

resource "uptimepage_status_page_component" "c" {
  status_page_id = uptimepage_status_page.p.id
  target_id      = uptimepage_target.m.id
  public_name    = "Member"

  depends_on = [uptimepage_status_page_section.s]
}

data "uptimepage_monitor_group" "byname" {
  name = uptimepage_monitor_group.g.name

  depends_on = [uptimepage_target.m]
}
`

func sectionImportID(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources["uptimepage_status_page_section.s"]
	if !ok {
		return "", fmt.Errorf("section not in state")
	}
	return rs.Primary.Attributes["status_page_id"] + ":" + rs.Primary.ID, nil
}

// TestAccMonitorGroup_sectionRoundTrip: every step's re-plan must be empty, so
// the member's own tags, the adopted row, the group's rule, the section heading
// and its member display all read back as written. Destroy then resets the
// adopted row instead of failing on it.
func TestAccMonitorGroup_sectionRoundTrip(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(testAccMonitorGroupSection, true, "Acc", "all", "collapsed"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_rule", "all"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_count", "2"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "below_rule_notice", "false"),
					resource.TestCheckResourceAttr("uptimepage_status_page_section.s", "member_display", "collapsed"),
					resource.TestCheckResourceAttr("data.uptimepage_monitor_group.byname", "down_rule", "all"),
					resource.TestCheckResourceAttrPair("uptimepage_target.m", "group_id", "uptimepage_monitor_group.g", "id"),
					resource.TestCheckNoResourceAttr("uptimepage_target.m", "group_name"),
					resource.TestCheckResourceAttrPair("uptimepage_status_page_component.c", "section_id", "uptimepage_status_page_section.s", "id"),
					resource.TestCheckResourceAttr("uptimepage_status_page_component.c", "public_name", "Member"),
					resource.TestCheckResourceAttrPair("data.uptimepage_monitor_group.byname", "id", "uptimepage_monitor_group.g", "id"),
					resource.TestCheckResourceAttr("data.uptimepage_monitor_group.byname", "member_count", "1"),
				),
			},
			{
				ResourceName:      "uptimepage_monitor_group.g",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "uptimepage_status_page_section.s",
				ImportState:       true,
				ImportStateIdFunc: sectionImportID,
				ImportStateVerify: true,
			},
			{
				Config: fmt.Sprintf(testAccMonitorGroupSection, false, "Acc DNS", "count", "hidden"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "alert_as_one", "false"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_rule", "count"),
					resource.TestCheckResourceAttr("uptimepage_status_page_section.s", "heading", "Acc DNS"),
					resource.TestCheckResourceAttr("uptimepage_status_page_section.s", "member_display", "hidden"),
				),
			},
		},
	})
}

// A label group made by an untrimmed group_name, then the same monitor moved
// to a declared group by id: the first apply must keep the config's spelling,
// and the switch must send group_id alone.
const testAccTargetByName = `
resource "uptimepage_target" "m" {
  name       = "acc-group-by-name"
  interval   = 60
  group_name = " acc label "
  check      = { type = "manual" }
}
`

const testAccTargetByID = `
resource "uptimepage_monitor_group" "g" {
  name = "acc label 2"
}

resource "uptimepage_target" "m" {
  name     = "acc-group-by-name"
  interval = 60
  group_id = uptimepage_monitor_group.g.id
  check    = { type = "manual" }
}
`

func TestAccTarget_groupNameThenGroupID(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6,
		Steps: []resource.TestStep{
			{
				Config: testAccTargetByName,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimepage_target.m", "group_name", " acc label "),
					resource.TestCheckNoResourceAttr("uptimepage_target.m", "group_id"),
				),
			},
			{
				Config: testAccTargetByID,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("uptimepage_target.m", "group_id", "uptimepage_monitor_group.g", "id"),
					resource.TestCheckNoResourceAttr("uptimepage_target.m", "group_name"),
				),
			},
		},
	})
}

// A group whose config names no rule, on a page as a section whose config
// names no member display. %[1]t is alert_again and %[2]q the heading, the
// settings the second apply changes.
const testAccGroupLeftToTheApp = `
resource "uptimepage_monitor_group" "g" {
  name        = "acc-app-rule"
  alert_again = %[1]t
}

resource "uptimepage_status_page" "p" {
  slug = "acc-app-rule-page"
  name = "acc app rule page"
}

resource "uptimepage_status_page_section" "s" {
  status_page_id = uptimepage_status_page.p.id
  group_id       = uptimepage_monitor_group.g.id
  heading        = %[2]q
}
`

// TestAccMonitorGroup_keepsWhatTheAppSet: the config names neither a rule nor
// a member display, so ones set in the app must show no drift and come through
// an apply that changes something else on both resources.
func TestAccMonitorGroup_keepsWhatTheAppSet(t *testing.T) {
	var groupID, pageID, sectionID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(testAccGroupLeftToTheApp, true, "Acc"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_rule", "count"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_count", "1"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "below_rule_notice", "true"),
					resource.TestCheckResourceAttr("uptimepage_status_page_section.s", "member_display", "shown"),
					func(s *terraform.State) error {
						resources := s.RootModule().Resources
						groupID = resources["uptimepage_monitor_group.g"].Primary.ID
						pageID = resources["uptimepage_status_page.p"].Primary.ID
						sectionID = resources["uptimepage_status_page_section.s"].Primary.ID
						return nil
					},
				),
			},
			{
				PreConfig: func() { changeInTheApp(t, groupID, pageID, sectionID) },
				Config:    fmt.Sprintf(testAccGroupLeftToTheApp, false, "Acc DNS"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "alert_again", "false"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_rule", "all"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "down_count", "3"),
					resource.TestCheckResourceAttr("uptimepage_monitor_group.g", "below_rule_notice", "false"),
					resource.TestCheckResourceAttr("uptimepage_status_page_section.s", "heading", "Acc DNS"),
					resource.TestCheckResourceAttr("uptimepage_status_page_section.s", "member_display", "hidden"),
				),
			},
		},
	})
}

// changeInTheApp gives the group another rule and hides the section's members.
// Both bodies repeat the first step's other settings: the group's because the
// client sends them all, the section's heading because a null one clears it.
func changeInTheApp(t *testing.T, groupID, pageID, sectionID string) {
	t.Helper()
	ctx := context.Background()
	api := client.New(os.Getenv(envEndpoint), os.Getenv(envToken), os.Getenv(envOrg), nil)
	_, err := api.UpdateGroup(ctx, groupID, client.MonitorGroupInput{
		Name: "acc-app-rule", RenotifyIntervalSecs: 3600, AlertAgain: true,
		DownRule: new(client.DownRuleAll), DownCount: new(uint32(3)), BelowRuleNotice: new(false),
	})
	if err != nil {
		t.Fatalf("set the rule in the app: %v", err)
	}
	err = api.UpdateSection(ctx, pageID, sectionID, client.StatusPageSectionUpdate{
		Heading: new("Acc"), MemberDisplay: client.MemberDisplayHidden,
	})
	if err != nil {
		t.Fatalf("hide the members in the app: %v", err)
	}
}

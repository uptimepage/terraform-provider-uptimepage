resource "uptimepage_notification_channel" "ops" {
  name = "ops slack"
  config = {
    type  = "slack"
    slack = { webhook_url = var.slack_webhook_url }
  }
}

# One incident and one page for every DNS record of the domain: the first
# record down opens the group incident, later ones join it.
resource "uptimepage_monitor_group" "dns" {
  name                   = "example.com DNS"
  alert_as_one           = true
  alerts                 = [{ channel_id = uptimepage_notification_channel.ops.id }]
  renotify_interval_secs = 1800
  alert_again            = true
  tags                   = ["dns", "p0"]
}

# Four nameservers answer for the domain, so one of them failing is not yet an
# outage. The group is down, and pages, only when every one fails; below that
# its channels get a notice. For a quorum use down_rule = "count" with
# down_count.
resource "uptimepage_monitor_group" "nameservers" {
  name              = "example.com nameservers"
  alert_as_one      = true
  alerts            = [{ channel_id = uptimepage_notification_channel.ops.id }]
  down_rule         = "all"
  below_rule_notice = true
}

resource "uptimepage_target" "ns" {
  name     = "example.com NS"
  interval = 300
  group_id = uptimepage_monitor_group.dns.id
  check = {
    type = "dns"
    dns = {
      domain      = "example.com"
      record_type = "NS"
    }
  }
}

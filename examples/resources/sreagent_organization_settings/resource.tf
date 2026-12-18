resource "sreagent_organization_settings" "this" {
  alert_storm_threshold = 25
  timezone              = "America/Sao_Paulo"

  # The outcome lines SRE Agent writes into a card's Slack threads: en or es.
  language = "es"

  # The events NOT posted in those threads, as the whole set ([] posts
  # everything). A failed or declined fix or change is always posted.
  slack_thread_events_off = ["column_moves", "comments"]

  # The emoji shown first when someone adds a reaction, in order, written as the
  # emoji itself (never a :name:). [] uses SRE Agent's twelve.
  reaction_quick_row = ["\u2705", "\U0001F44D", "\U0001F680", "\U0001F440"]

  # Whether board tiles show a card's most used reactions. On by default; each
  # person can choose otherwise on their account page, and their choice wins.
  board_tile_reactions = false

  # How many hours the board shows who is looking at a card after they put eyes
  # on it: 4, 8, 24 (the default) or 72. 0 shows them until they remove the
  # reaction (the platform stores that as null, which has no number).
  looking_window_hours = 72

  # The reaction meanings switched off, as the whole set: looking (eyes on a card
  # makes the person a watcher and shows their face on its tile), take_it (a
  # raised hand on a card nobody is assigned to assigns it to them), tell_author
  # (people are told when others react to their cards and comments) and
  # answer_feedback (a thumbs on an assistant answer is recorded as a rating).
  # [] leaves all four on.
  reaction_meanings_off = ["take_it", "answer_feedback"]

  # The emoji shown before each board column's name, as the whole set: a map from
  # a column (backlog, triage, todo, in_progress, blocked, done) to one emoji. A
  # column left out has no emoji, and {} removes them all.
  board_column_emoji = {
    in_progress = "\U0001F680"
    done        = "\u2705"
  }

  # How reactions travel between a card and its Slack threads: both (the
  # default), from_slack (a reaction in Slack shows on the card and SRE Agent adds
  # none) or off.
  slack_reaction_sync = "from_slack"

  # Whether SRE Agent's messages in a card's Slack thread carry the board's
  # counts. On by default.
  slack_reaction_counts = false
  # Which Slack threads a holder of the ticket webhook token may link a card to:
  # own (the default: the organization's own channels) or any (any channel the
  # bot is in).
  slack_thread_link_scope = "own"

  # What happens to an alert webhook delivery nobody proved (no webhook secret,
  # no signature from one of the organization's SNS topics): automation (the
  # default: accepted, notifies and pages, but starts no runbook or other
  # automatic step without a person), always (refused) or never (accepted and
  # trusted, so anyone holding the webhook URL could start an auto-execute
  # runbook).
  webhook_verification = "automation"

  # The SNS topics a signed CloudWatch or CloudTrail delivery is accepted from,
  # as the whole list (at most 50). [] accepts a topic in the account of one of
  # the organization's own AWS sources.
  webhook_sns_topic_arns = ["arn:aws:sns:us-east-1:111122223333:alerts"]

  # Who may read the organization's alerts and status with /sre-alerts and
  # /sre-status: members (the default) or workspace (anybody in the connected
  # Slack workspace).
  slack_command_readers = "members"

  # What a security alert does that an approved infrastructure apply explains:
  # quiet (the default: kept and listed, nothing posted or paged) or notify.
  apply_explained_alerts = "quiet"
}

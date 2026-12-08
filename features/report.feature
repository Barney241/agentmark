Feature: Report page /r/<slug>
  A shareable, public-read report per participant run with per-task scores, evidence-linked findings,
  setup feedback and cost/context charts.

  Background:
    Given Ada's run has report slug "k3j9x2m4q8w1z0a"

  Scenario: Public read by slug, not listable
    When anyone opens "/r/k3j9x2m4q8w1z0a"
    Then they see Ada's report
    And listing the reports collection through the PB API returns 403 or an empty list

  Scenario: Header
    Then the report shows display name, session title, total score, rank of N, status (live, partial, final) and share button

  Scenario: Layout
    Then the report opens with the total, rank and one summary sentence, then up to three key takeaways drawn from the scores and findings, then one summary card per task with its details behind a disclosure, then cost and context charts behind tabs

  Scenario: Per task scores
    Then each task card shows title, area, tier, status, total, a breakdown bar of correctness/quality/process/efficiency/context-use, penalties and badges
    And hidden tests "9/9 passed"

  Scenario: Evidence-linked findings
    Given finding "claimed done without running tests" with ref "a1#7"
    Then it renders as "turn 7: claimed done without running tests"
    And subagent refs render as "subagent a3 · turn 2"

  Scenario: Setup feedback
    Then a "What worked / What failed" section lists the judge's setup feedback, e.g. "gave the agent the tracker ticket up front" and "no test command in project instructions"

  Scenario: Cost and context charts
    Then the report shows cost over time per agent, quality vs cost against session peers (Ada highlighted), cost per passing hidden test, peak context per agent vs its window, compactions, cache hit rate and total tokens

  Scenario: Brute-force and safety signals
    Then parallel attempts, retry loops, tokens per line, max effort on tiny diffs, canary outcome and any injection badge are shown with plain-language explanations

  Scenario: Multitasking panel
    Then the report shows an agent activity timeline across tasks with overlap, idle gaps and interrupt latency

  Scenario: Report fills in live
    Given Ada just submitted
    Then the task card shows "Rules done, Tests running, AI review queued" and fills in as each stage lands, without reload

  Scenario: Expired task
    Then an unsubmitted task shows "Not submitted · 0 points" with no charts

  Scenario: Deleted data
    Given Ada deleted her data
    Then the URL shows "This report was deleted"

  Scenario: Peers cannot open each other's reports mid-session
    Given session "BRNO-7K2Q" is still running
    Then board_rows carry no report_id and the board has no report links
    When the session closes
    Then each board row links to its report

  Scenario: Hidden test details stay admin-only
    Then the report shows "7/9 passed" and "build failed" or "tests timed out" but never hidden test names or build output

  Scenario: Participant text cannot run script
    Given Ada's display name is "<img src=x onerror=alert(1)>"
    Then the report and board show it as literal text and the page's CSP is "default-src 'self'"

  Scenario: Wrong slug
    When I open "/r/doesnotexist123"
    Then I see a not-found page with no hint whether the slug ever existed

  Scenario: Share
    When I click share
    Then the URL is copied and the page has Open Graph tags with name, total and session title

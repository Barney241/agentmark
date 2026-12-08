Feature: Admin view for the organizer
  /admin is protected by a shared secret from AGENTMARK_ADMIN_SECRET or AGENTMARK_ADMIN_SECRET_FILE.
  Every admin action is audit-logged.

  Background:
    Given AGENTMARK_ADMIN_SECRET_FILE points at a file containing "correct-horse-battery-staple"

  # Auth

  Scenario: Login with the right secret
    When I open "/admin"
    Then I am redirected to "/admin/login"
    When I submit secret "correct-horse-battery-staple" and name "Organizer"
    Then I get cookie "am_admin" with HttpOnly, Secure, SameSite=Strict and Max-Age 43200
    And I land on the sessions page
    And the audit log has "login.ok" by "Organizer"

  Scenario: Wrong secret
    When I submit secret "wrong"
    Then I get 401 "bad_secret", and no cookie; the check is a constant-time compare of SHA-256 digests
    And the audit log has "login.failed" with my IP hash and never the submitted value

  Scenario: No secret configured
    Given neither AGENTMARK_ADMIN_SECRET nor AGENTMARK_ADMIN_SECRET_FILE is set
    When I open "/admin" or call any "/api/am/admin/*" route
    Then I get 404 "admin_disabled"
    And the server log says "admin view disabled: no AGENTMARK_ADMIN_SECRET"

  Scenario: Secret too short
    Given AGENTMARK_ADMIN_SECRET is "admin"
    Then agentmarkd logs an error and the admin view stays disabled

  Scenario: Secret file wins over env
    Given both AGENTMARK_ADMIN_SECRET and AGENTMARK_ADMIN_SECRET_FILE are set
    Then only the file's secret logs in

  Scenario: Expired session cookie
    Given I logged in 12 hours and 1 minute ago
    When I load "/admin/s/abc/monitor"
    Then I am redirected to "/admin/login" and the API returns 401 "admin_login_required"

  Scenario: Forged or revoked cookie
    When I send a cookie "am_admin" that is not in admin_sessions, or was logged out
    Then I get 401 "admin_login_required"

  Scenario: Brute force from one IP
    When one IP submits 8 wrong secrets within 15 minutes
    Then attempts 6, 7 and 8 are answered after a delay of 2, 4 and 8 seconds, growing to at most 60 s
    And more than 10 attempts per minute from that IP get 429 "rate_limited" from the PocketBase limiter
    And each attempt is audit-logged

  Scenario: Wrong attempts from others never lock the organizer out
    Given participants on the venue NAT IP sent 20 wrong secrets
    When I log in from another IP with the right secret
    Then I get the cookie without any delay, because there is no global lock

  Scenario: Client IP behind a reverse proxy
    Given AGENTMARK_TRUSTED_PROXY_HEADERS is "X-Forwarded-For"
    Then failures are counted per forwarded client IP, not per proxy IP
    Given it is unset
    Then the proxy IP is used and a startup warning says rate limits see one client

  Scenario: Secret never travels in URLs
    When I request "/admin/login?secret=correct-horse-battery-staple"
    Then it is not accepted as a login and the query string is not logged

  Scenario: Cross-site request
    Given a valid admin cookie
    When a POST to "/api/am/admin/sessions" arrives with Origin "https://evil.example"
    Then it gets 403 "bad_origin"

  Scenario: Logout
    When I click logout
    Then the admin session row is revoked (kept so audit rows keep their admin_session link), the cookie is cleared, and the old cookie value no longer works

  Scenario: PocketBase superuser UI is separate
    Given AGENTMARK_PB_ADMIN_UI is "off"
    Then "/_/" returns 404
    Given it is "on"
    Then "/_/" requires a PocketBase superuser created with "agentmarkd superuser upsert <email> <password>"

  # Pages

  Scenario: Sessions
    When I create a session with join code auto-generated, n_tasks 3, time box 75, seed, tier mix, tag filter or track choice, and interrupts
    Then it appears in the list as "draft"
    And I can open, stop (pause joins and starts) and close it
    And each action is audit-logged with before and after values

  Scenario: Roster import from CSV or paste
    When I paste "email,display_name\nada@example.com,Ada L.\nbad-line"
    Then 1 row is added and line 3 is rejected with "missing email"
    And the roster lists claimed state, devices and last seen
    When I revoke Ada's device
    Then her CLI gets "device revoked" and the audit log records it

  Scenario: Task registry
    Then I see every task with area, stack tags, tier, minutes, calibration status and stats
    When I mark "hello-api" public
    Then its card appears on "/tasks" without brief, canary or hidden details
    When I disable "csv-import"
    Then new sessions cannot pick it, even after the next sync, and existing runs keep it

  Scenario: Live monitor
    Given session "BRNO-7K2Q" is running
    Then I see each participant with claimed/started state, per-task status, live spend, active agents, last activity and flags
    And it refreshes every 5 seconds without reload

  Scenario: Submissions
    When I open Ada's "login-rate-limit" submission
    Then I see the diff, answers, trajectory summary, stage status, scores, hidden test case names, build log tail, findings and raw judge JSON
    And Ada's diff and answers are rendered as text, so an injected "<script>" never runs
    When I click re-grade
    Then rules, tests and metrics jobs are queued
    When I click re-judge with model "claude-opus-5-5"
    Then judge jobs are queued with that model

  Scenario: Score override needs a reason
    When I override Ada's task total to 70 without a reason
    Then it is rejected with "reason required (min 10 chars)"
    When I give reason "hidden test flaky on timezone"
    Then the override applies, the board marks it "adjusted" and the audit log stores before, after and reason
    When I remove the override
    Then the computed score is restored and that is audit-logged too

  Scenario: Canary hits and injection flags
    Then the flags page lists canary hits with time, path, IP hash and user agent, canary outcomes per task, and judge-injection flags with status suspected, confirmed or dismissed and their refs
    When I dismiss a confirmed injection flag with a reason
    Then the penalty and badge are removed and the action is audit-logged

  Scenario: Pricing and judge settings
    When I change the output price of "claude-sonnet-5-5"
    Then the row origin becomes "admin" and affected metrics can be recomputed with one click
    When I set the default judge model
    Then new judge jobs use it

  Scenario: Data retention and deletion
    When I set retention to 14 days for a session
    Then the purge date updates
    When I delete Ada's data and type her display name to confirm
    Then her data is purged as in "Delete my data" and the audit log keeps only "participant.delete" with her participant id

  Scenario: Audit log page
    Then I can filter the audit log by action and target and every row shows actor, action, target, time and reason
    And no API route can edit or delete audit rows

  Scenario: Same design as the public pages
    Then admin pages use the same components, dark and light themes, and mobile layouts

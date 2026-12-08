Feature: Identity and one try
  Workshop identity is a session join code plus either a name or an admin-loaded roster email. A device token is issued on first join.
  Every person gets exactly one run per session and one submission per task.

  Background:
    Given session "BRNO-7K2Q" is open
    And the roster contains "ada@example.com" as "Ada L." and "bob@example.com" as "Bob K."

  Scenario: First join claims the roster row and issues a device token
    When I run "agentmark join BRNO-7K2Q" and enter "ada@example.com"
    Then the server returns a device token starting with "amd_"
    And the token is stored in "$XDG_CONFIG_HOME/agentmark/config.json" with mode 0600
    And the server stores only the SHA-256 of the token
    And the roster row "ada@example.com" has claimed_at set
    And the feed shows "Ada L. joined"

  Scenario: Joining with just a name creates the participant
    When I run "agentmark join BRNO-7K2Q" and enter the name "Cara M."
    Then the server returns a device token starting with "amd_"
    And the session has a participant "Cara M." with no email, claimed on this device
    And the feed shows "Cara M. joined"

  Scenario: Name matching ignores case and extra spaces, so a taken name is refused
    Given "Cara M." joined by name on laptop A
    When someone joins "BRNO-7K2Q" by name as "  cara   m. " from laptop B
    Then they get 409 "name_taken" with a hint to add a surname initial or run "agentmark link"
    And no device token is issued for laptop B

  Scenario: A name the organizer pre-loaded is claimed on first join
    Given the organizer pre-loaded the name "Dan P." with no email
    When I join "BRNO-7K2Q" by name as "dan p."
    Then I get 200 and a device token
    And the pre-loaded row "Dan P." is claimed instead of a new participant being created

  Scenario: A roster name that has an email cannot be claimed by name
    When someone joins "BRNO-7K2Q" by name as "ada l." from laptop B
    Then they get 409 "name_taken" with a hint to join with "agentmark join --email"
    And the roster row "ada@example.com" is still unclaimed

  Scenario: Roster email join still works next to name joins
    Given "Cara M." joined by name on laptop A
    When I join with "ada@example.com"
    Then I am joined as "Ada L."

  Scenario Outline: A join sends exactly one of name or email
    When I post a join for "BRNO-7K2Q" with <fields>
    Then I get 400 "bad_request"

    Examples:
      | fields                                     |
      | name "Ada L." and email "ada@example.com"  |
      | neither name nor email                     |

  Scenario: Email matching is case-insensitive and trimmed
    When I join with " Ada@Example.com "
    Then I am joined as "Ada L."

  Scenario: Unknown code and unknown email look the same
    When I join "BRNO-0000" with "ada@example.com"
    Then I get 404 "unknown_code"
    When I join "BRNO-7K2Q" with "eve@example.com"
    Then I get 404 "unknown_code" with the same message

  Scenario: Re-join from the same device is a no-op
    Given I joined as "ada@example.com" on this device
    When I run "agentmark join BRNO-7K2Q" again
    Then no new device token is issued
    And the CLI prints "Already joined as Ada L."

  Scenario: A second device needs a link code
    Given "ada@example.com" is claimed on laptop A
    When I join as "ada@example.com" from laptop B
    Then I get 202 "link_required" and the CLI tells me to run "agentmark link" on laptop A
    When I run "agentmark link" on laptop A
    Then it prints a one-time code valid for 10 minutes
    When I run "agentmark link <code>" on laptop B
    Then laptop B gets its own device token for the same participant
    And both devices see the same run

  Scenario: Expired or reused link code
    Given a link code issued 11 minutes ago
    When I claim it
    Then I get 410 "expired"
    Given a link code that was already used
    When I claim it
    Then I get 410 "expired"

  Scenario: Admin approves a second device when the first is gone
    Given "ada@example.com" is claimed on a laptop that died
    And Ada joined from laptop B and got "link_required"
    When the admin approves the pending device for "Ada L."
    Then laptop B receives a device token on its next join attempt
    And the audit log records the approval

  Scenario: Someone claims another person's roster row
    Given Eve claimed "bob@example.com" before Bob
    When the admin resets the claim for "Bob K."
    Then Eve's device tokens are revoked
    And Bob can join as "bob@example.com"
    And a run already started by Eve is kept for admin review with status "reset" and her board row is removed
    When Bob runs "agentmark start"
    Then he gets a new run with a fresh clock and new assignments, because the one-run index ignores reset runs

  Scenario: One run per participant
    Given Ada has started her run
    When Ada calls start again from any device
    Then the same run is returned
    And the database has exactly one non-reset run for (session, Ada) enforced by a partial unique index

  Scenario: Deleting data is not a second try
    Given Ada ran "agentmark delete"
    When she joins "BRNO-7K2Q" again with "ada@example.com"
    Then she gets 409 "deleted" and the roster row stays tombstoned

  Scenario: Revoked device
    Given the admin revoked Ada's device token
    When Ada runs "agentmark status"
    Then the CLI exits non-zero with "device revoked; ask the organizer"

  Scenario: Joining a closed session
    Given session "BRNO-7K2Q" is closed
    When Bob joins
    Then he gets 409 "session_closed"

  Scenario: Join brute force is rate limited per IP and code
    When one IP sends 31 failed joins for "BRNO-7K2Q" within one minute
    Then the 31st gets 429 "rate_limited"
    And successful joins from that IP are not counted

  Scenario: A whole room behind one NAT IP can join
    Given 60 participants share one public IP
    When they all join "BRNO-7K2Q" within 2 minutes with correct emails
    Then every join succeeds
    And their later device-authed calls are rate limited per device token, not per IP

  @later
  Scenario: Public session with GitHub
    Given a public session "OPEN-2027"
    When I run "agentmark join OPEN-2027" and complete GitHub OAuth in the browser
    Then my PocketBase user is bound to my GitHub user id
    And a second PocketBase account for the same GitHub id is rejected
    And I get one run in "OPEN-2027"

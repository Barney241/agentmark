Feature: Signed in on the web
  Attendees see their own session in the browser. `agentmark open` signs a browser in with a one-time link,
  and the join page signs its own browser in as soon as its command runs in the terminal.

  Background:
    Given session "BRNO-7K2Q" is open
    And the roster contains "ada@example.com" as "Ada L." and "bob@example.com" as "Bob K."

  Scenario: agentmark open signs the browser in and My session shows the tasks
    Given Ada has started her run
    When Ada runs "agentmark open" on a machine without a display
    Then the CLI prints a one-time sign-in link and says it works once
    When Ada's browser follows the sign-in link
    Then the browser is sent to "/me" without the code in the address and the response sets "Referrer-Policy: no-referrer"
    And Ada's browser shows "Ada L." with every assigned task and its folder on "/me"
    And the header of every public page in Ada's browser says "Signed in as Ada L."

  Scenario: Join and start print the browser link
    When Bob joins with the CLI
    Then the CLI prints "Open your session in the browser: "
    When Bob runs "agentmark start" with the CLI
    Then the CLI prints "Open your session in the browser: "

  Scenario: A used sign-in link and an expired one say to run agentmark open again
    Given Ada's browser is signed in with "agentmark open"
    When another browser opens the same sign-in link
    Then that browser gets 410 and a page that says to run "agentmark open" again
    When Ada runs "agentmark open" on a machine without a display
    And 11 minutes pass before Ada's browser follows the sign-in link
    Then that browser gets 410 and a page that says to run "agentmark open" again

  Scenario: Signing out ends the web session
    Given Ada's browser is signed in with "agentmark open"
    When Ada presses "Sign out" in her browser
    Then Ada's browser is signed out and "/me" asks her to run "agentmark open"

  Scenario: Revoking the device ends the web session
    Given Ada's browser is signed in with "agentmark open"
    When the admin revokes Ada's device
    Then Ada's browser is signed out and "/me" asks her to run "agentmark open"

  Scenario: A deleted participant cannot sign in
    Given Ada ran "agentmark open" and kept the sign-in link
    When Ada ran "agentmark delete"
    And Ada's browser follows the sign-in link
    Then that browser gets 410 and a page that says to run "agentmark open" again

  Scenario: The join page signs its browser in once the command runs
    Given a browser on the join page for "BRNO-7K2Q" got a pair code
    And the browser's pairing status is "waiting"
    When Cara runs the join page's command "agentmark join --pair" with the name "Cara M."
    Then the CLI prints "Signed in the browser that showed you this command"
    And the CLI prints "If that wasn't your browser, run `agentmark signout --all`."
    And the browser's pairing status turns "signed_in" for "Cara M." and "/me" shows "Cara M."
    And the pair code no longer signs anyone in

  Scenario: The join command without a pair code still works
    When Dan joins "BRNO-7K2Q" by name as "Dan P." without a pair code
    Then the CLI prints "Joined"
    And no browser pairing was bound

  Scenario: A taken name keeps the join page's pair code for the retry
    Given a browser on the join page for "BRNO-7K2Q" got a pair code
    When Cara runs the join page's command "agentmark join --pair" with the taken name "Bob K."
    Then the CLI says to try another name with the same pair code
    When Cara runs the join page's command "agentmark join --pair" with the name "Cara M."
    Then the browser's pairing status turns "signed_in" for "Cara M." and "/me" shows "Cara M."

  Scenario: An expired pair code says how to get a new one
    Given a browser on the join page for "BRNO-7K2Q" got a pair code
    And the pair code has expired
    When Cara runs the join page's command "agentmark join --pair" with the name "Cara M."
    Then the CLI prints "That browser link expired or was already used. Reload the join page and copy the new command, or run `agentmark open`."
    And no browser pairing was bound

  Scenario: A machine that already joined signs a browser in only when asked
    Given a browser on the join page for "BRNO-7K2Q" got a pair code
    When Ada runs the join page's command "agentmark join --pair" on her joined machine
    Then the CLI prints "agentmark open --pair"
    And no browser pairing was bound
    When Ada runs "agentmark open --pair" with that pair code
    Then the CLI prints "Signed in the browser that showed you this command"
    And the browser's pairing status turns "signed_in" for "Ada L." and "/me" shows "Ada L."

  Scenario: agentmark signout --all ends every web session
    Given Ada's browser is signed in with "agentmark open"
    When Ada runs "agentmark signout --all"
    Then the CLI prints "Signed out 1 browser session"
    And Ada's browser is signed out and "/me" asks her to run "agentmark open"

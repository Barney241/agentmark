Feature: Install and onboarding
  A participant installs the agentmark CLI and joins a session with one command.

  Background:
    Given an agentmarkd server at "https://am.example.com" with AGENTMARK_PUBLIC_URL set to that URL
    And GitHub Release "v0.3.0" has agentmark archives for linux, darwin and windows on amd64 and arm64 with checksums.txt
    And session "BRNO-7K2Q" is open with "ada@example.com" on its roster

  Scenario: The served install script has the server URL baked in
    When I GET "/install.sh"
    Then the response is 200 with content type "text/x-shellscript"
    And the script contains AGENTMARK_URL "https://am.example.com"
    And the script pins release "v0.3.0"

  Scenario Outline: One-line install and join on supported platforms
    Given a clean <os> <arch> machine with git installed
    When I run "curl -fsSL https://am.example.com/install.sh | sh -s BRNO-7K2Q"
    Then the archive "agentmark_0.3.0_<os>_<arch>.tar.gz" is downloaded and its SHA-256 matches checksums.txt
    And "agentmark" is installed to "~/.local/bin"
    And "agentmark join --server https://am.example.com BRNO-7K2Q </dev/tty" starts and asks for my name on the terminal

    Examples:
      | os     | arch  |
      | linux  | amd64 |
      | linux  | arm64 |
      | darwin | amd64 |
      | darwin | arm64 |

  Scenario: Install with a name joins without a prompt
    When I run "curl -fsSL https://am.example.com/install.sh | sh -s BRNO-7K2Q Grace Hopper"
    Then "agentmark" is installed
    And I am joined as "Grace Hopper" without being asked anything

  Scenario: A name with spaces and an apostrophe arrives as one name
    When I run "curl -fsSL https://am.example.com/install.sh | sh -s BRNO-7K2Q 'Mary  O'\''Brien'"
    Then "agentmark" is installed
    And I am joined as "Mary O'Brien" without being asked anything

  Scenario: Install with the join page's pair code signs that browser in
    Given a browser on the join page for "BRNO-7K2Q" got a pair code
    When I run the join page's install command for "Grace Hopper"
    Then I am joined as "Grace Hopper" without being asked anything
    And the browser's pairing status turns "signed_in" for "Grace Hopper" and "/me" shows "Grace Hopper"

  Scenario: Install without a join code only installs
    When I run "curl -fsSL https://am.example.com/install.sh | sh"
    Then "agentmark" is installed
    And no join is attempted
    And the script prints "Run: agentmark join --server https://am.example.com <CODE>"

  Scenario: No terminal under curl | sh
    Given "/dev/tty" cannot be opened, as in a CI job
    When I run "curl -fsSL https://am.example.com/install.sh | sh -s BRNO-7K2Q"
    Then "agentmark" is installed, no join runs, and the script prints "Run: agentmark join --server https://am.example.com BRNO-7K2Q"

  Scenario: Custom install directory
    Given AGENTMARK_BIN_DIR is "/opt/bin"
    When I run the install script
    Then "agentmark" is installed to "/opt/bin"

  Scenario: Checksum mismatch aborts the install
    Given the downloaded archive does not match checksums.txt
    When I run the install script
    Then it exits non-zero with "checksum mismatch"
    And nothing is written to the install directory

  Scenario: Unsupported platform
    Given a freebsd amd64 machine
    When I run the install script
    Then it exits non-zero with "unsupported platform freebsd/amd64" and a link to the releases page

  Scenario: ~/.local/bin is not on PATH
    Given "~/.local/bin" is not on PATH
    When the install finishes
    Then the script prints the exact line to add it to PATH
    And it still runs the join with the absolute binary path

  Scenario: Windows installs from the release binary
    Given a Windows amd64 machine
    When I download "agentmark_0.3.0_windows_amd64.zip" from the release and run "agentmark.exe join --server https://am.example.com BRNO-7K2Q"
    Then I am joined exactly as on linux

  Scenario: CLI older than the server minimum
    Given the server reports min_cli "0.3.0"
    And my CLI is "0.2.1"
    When I run any agentmark command against the server
    Then it exits non-zero with "agentmark 0.2.1 is too old for this server; rerun the install command"

  Scenario: Git is missing
    Given git is not installed
    When I run "agentmark start"
    Then it exits non-zero with "git is required" and makes no server call that starts the clock

  Scenario: npx downloads, verifies and runs the matching release binary
    Given Node.js is installed
    When I run "npx @barney241/agentmark join --server https://am.example.com BRNO-7K2Q"
    Then the archive for this machine is downloaded and its SHA-256 matches checksums.txt
    And the binary is cached under the user cache directory and nothing is installed to "~/.local/bin"
    And "agentmark join --server https://am.example.com BRNO-7K2Q" starts and asks for my name on the terminal

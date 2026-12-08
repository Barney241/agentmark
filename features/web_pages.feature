Feature: Web design
  Beautiful, modern, simple. Static embedded frontend, no SPA build step.

  Scenario Outline: Every page supports light and dark
    When I open "<page>" with the OS in dark mode
    Then the page renders in the dark theme
    And the theme toggle switches to light and is remembered in localStorage

    Examples:
      | page                    |
      | /                       |
      | /s/BRNO-7K2Q            |
      | /s/BRNO-7K2Q/projector  |
      | /r/k3j9x2m4q8w1z0a      |
      | /tasks                  |
      | /join/BRNO-7K2Q          |
      | /admin                  |

  Scenario Outline: Mobile layout
    When I open "<page>" at 375 px width
    Then nothing scrolls horizontally, tables become stacked cards and charts resize

    Examples:
      | page               |
      | /s/BRNO-7K2Q       |
      | /r/k3j9x2m4q8w1z0a |
      | /tasks             |
      | /join/BRNO-7K2Q    |

  Scenario: Landing page
    When I open "/"
    Then I see what agentmark measures in one sentence, a join form that continues to the join page, a secondary form to follow a leaderboard, how each task is scored, and a link to the task registry

  Scenario: Join page
    When I open "/join/brno-7k2q"
    Then the page carries the join code "BRNO-7K2Q" and the server's public URL for the join form
    And it lists six numbered steps: get your tools ready, install and join, start when the organizer says go, work on each task with your agent, submit each task, see your result
    And "GET /api/am/requirements" lists git, go, node and corepack with macOS and Linux install steps
    And once I enter my name it shows the one-line install command and the "agentmark join --name" command, each with a Copy button
    And the tools step shows the session's list with a macOS or Linux switch that defaults to the browser's system

  Scenario: The join command quotes the name for the shell
    When I open "/join/BRNO-7K2Q" and enter the name "Mary O'Brien"
    Then the install command ends with "sh -s BRNO-7K2Q 'Mary O'\''Brien'"
    And a POSIX shell reads the name as one argument and runs none of it

  Scenario: Join page with an unknown code
    When I open "/join/NOPE-0000"
    Then "GET /api/am/board/NOPE-0000" answers 404
    And the page says "We can't find that code" and shows no command

  Scenario: Public task registry
    When I open "/tasks"
    Then I see cards only for tasks marked public, with title, area, stack, tier, minutes and calibration summary
    And no brief text, canary, hidden test or rubric detail is in the page or in "GET /api/am/tasks"
    And the PocketBase records API for "tasks" answers 403 to anonymous requests

  Scenario: Leaderboard page stats
    When I open "/s/BRNO-7K2Q"
    Then each row shows rank, display name, one status signal, total and cost, with a live marker while agents run
    And selecting a row with a click or Enter expands its per-task statuses and scores, plain-language notes for its badges, and active agents
    And expanded rows stay expanded when realtime updates arrive
    And the header shows session title, time remaining, participants joined/started/finished, and median cost

  Scenario: Empty states
    Given a session with no participants yet
    Then the leaderboard says "No one has joined yet" and shows the join link "<host>/join/<CODE>" with a Copy button
    Given a report with no graded task yet
    Then it says "Grading starts when you submit your first task"

  Scenario: Loading states
    Then pages show skeleton rows while the first fetch is in flight, never a blank screen

  Scenario: Error states
    Given the server is unreachable
    Then the page shows "Reconnecting…" and keeps the last data visible

  Scenario: Accessibility
    Then all pages pass axe-core with no serious violations, charts have text alternatives, and every control is keyboard reachable

  Scenario: Static and embedded
    Then all assets are served from the agentmarkd binary via embed.FS with no CDN, and total JS per page is under 150 KB

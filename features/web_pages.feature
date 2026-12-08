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
      | /admin                  |

  Scenario Outline: Mobile layout
    When I open "<page>" at 375 px width
    Then nothing scrolls horizontally, tables become stacked cards and charts resize

    Examples:
      | page               |
      | /s/BRNO-7K2Q       |
      | /r/k3j9x2m4q8w1z0a |
      | /tasks             |

  Scenario: Landing page
    When I open "/"
    Then I see what agentmark measures in one sentence, the three join steps with the install command template, how each task is scored, and a link to the task registry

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
    Then the leaderboard says "No one has joined yet" and shows the join command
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

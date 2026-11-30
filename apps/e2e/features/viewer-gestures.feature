Feature: Photo viewer gestures
  Swipe past a threshold for next/previous. A short drag snaps back. Closing is
  the X and nothing else: a downward drag used to dismiss and was too easy to
  do by accident.

  Scenario: Swiping left opens the next photo
    Given I am signed in
    When I open the photo from "Monday, 31 August 2026"
    And I swipe the viewer left
    Then the viewer shows the photo from "Wednesday, 26 August 2026"

  Scenario: Swiping right opens the previous photo
    Given I am signed in
    When I open the photo from "Wednesday, 26 August 2026"
    And I swipe the viewer right
    Then the viewer shows the photo from "Monday, 31 August 2026"

  Scenario: A short drag snaps back
    Given I am signed in
    When I open the photo from "Monday, 31 August 2026"
    And I drag the viewer a short way left
    Then the viewer shows the photo from "Monday, 31 August 2026"

  Scenario: Dragging down leaves the photo where it is
    Given I am signed in
    When I open the photo from "Monday, 31 August 2026"
    And I drag the viewer down
    Then the viewer shows the photo from "Monday, 31 August 2026"

  @future @skip
  Scenario: Double-tap zooms the original
    Given I am signed in
    When I open the photo from "Monday, 31 August 2026"
    And I double-tap the viewer original
    Then the viewer original is zoomed

  @future @skip
  Scenario: Pinch opens zoom on the original
    Given I am signed in
    When I open the photo from "Monday, 31 August 2026"
    And I pinch the viewer original
    Then the viewer original is zoomed

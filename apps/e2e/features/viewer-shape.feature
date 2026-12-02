Feature: Photos shaped against the screen
  On a phone, a photo whose shape disagrees with the screen's is turned a
  quarter turn, so a landscape photo on an upright phone uses the long axis of
  the glass. The screen itself never turns: the buttons and the swipe
  directions stay where the hand is holding them.

  A wide screen turns nothing. The turn is a phone affordance — the reader
  there can turn the device to meet the picture — and on a laptop it only
  showed every portrait photo lying on its side.

  Fixtures wide.jpg and tall.jpg exist for this. Every other fixture is 48x48,
  and a square is never worth turning.

  @phone
  Scenario: A landscape photo is turned on an upright phone
    Given I am signed in
    When I open the photo from "Thursday, 20 August 2026"
    Then the photo is turned to fit the screen

  @phone
  Scenario: A portrait photo is left alone on an upright phone
    Given I am signed in
    When I open the photo from "Friday, 21 August 2026"
    Then the photo is not turned

  @wide
  Scenario: A portrait photo is left alone on a wide screen
    Given I am signed in
    When I open the photo from "Friday, 21 August 2026"
    Then the photo is not turned

  @wide
  Scenario: A landscape photo is left alone on a wide screen
    Given I am signed in
    When I open the photo from "Thursday, 20 August 2026"
    Then the photo is not turned

  Scenario: A square photo is never turned
    Given I am signed in
    When I open the photo from "Monday, 31 August 2026"
    Then the photo is not turned

  # The turn is drawn with a transform, and a CSS animation on `transform`
  # beats an inline style — which is how the crossfade on arrival used to undo
  # it for 280ms, so a turned photo arrived lying the wrong way round.
  @phone
  Scenario: A turned photo stays turned while it arrives
    Given I am signed in
    When I open the photo from "Friday, 21 August 2026"
    And I watch the viewer while it changes photo
    And I go to the next photo
    Then the photo from "Thursday, 20 August 2026" was never drawn the wrong way round

  Scenario: The next photo comes in alongside as you drag
    Given I am signed in
    When I open the photo from "Friday, 21 August 2026"
    And I drag the viewer left and hold
    Then I should see the next photo alongside
    When I release the drag
    Then the viewer shows the photo from "Thursday, 20 August 2026"

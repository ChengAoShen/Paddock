# mygo: a finger cannot extend the selection of a read-only Selectable container

Pinned: github.com/egoist/mygo v0.11.2-0.20261204000232-e577a4d76f94.

Seen on an iPhone in Paddock's side question sheet (app/nui/pages/session/side.go,
`ui.List(...).Selectable()`): a long press selects a word and shows the
system's Copy / Select All menu, but neither dragging the held finger nor
dragging the selection's ends extends it. The conversation's list
(items.go) is built the same way, so the gap is not the sheet's.

## Where (ui/)

- `touch.go` `longPress`: for a `flagSelectable` element it selects a word (a
  synthetic double click) and sets `t.swallow = true`. The moves of the same
  finger are then swallowed (`PointerMove` → `if t.swallow { … return true }`),
  so a hold-and-drag never reaches `moveTextSelection`.
- `touch_text.go` `handles` / `handleAt` / `dragHandle`: handles exist only for
  `rt.focused` with a `textAdapter` / `textClient` (text inputs). A container
  selection (`rt.selection`, its `scope`) has no handles to draw or take.

Reproduced headlessly: long press on a `List(...).Selectable()` in
`ui.NewTester`, then `FingerMove` across the line. `SelectedTexts()` stays at the
first word, inside a `DialogBase` or not.

Not the cause: Paddock's navgesture plugin (app/navgesture/ios) only disables
`interactiveContentPopGestureRecognizer` (still in place), and the sheet
(`nui.GuardDialog` + `PhoneSheet`) has no drag-to-dismiss pan.

## What would fix it upstream

1. After a long press on selectable text, the finger's moves extend the
   selection (`rt.selection.dragging = true`, the press kept on the paragraph)
   instead of being swallowed, as iOS's own text does.
2. Handles for a container selection, the way `handles()` gives them to an input:
   bounds from `textSelectionBounds()`, and `dragHandle` moving
   `rt.selection.anchor` / `caret` through `textPointAt`.

Until then a person can copy a whole side answer with its Copy button.

# mygo: a finger cannot extend the selection of a read-only Selectable container

**Done:** merged upstream as egoist/mygo#4282 on 2026-12-25, in v1.0.0-beta.16 and later. Paddock is on beta.19 since 2026-12-29.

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

## The patch (docs/upstream/mygo-touch-selection.patch)

Against the pinned version above, in three ordered parts, each with its tests
in `ui/touch_selection_test.go`; upstream can take the first alone.

1. `touch.go`: after a long press chooses a word of a Selectable container,
   `touchPan.selecting` sends the same finger's moves to `moveTextSelection`
   (with the magnifier) instead of swallowing them. The lift still clicks
   nothing and brings the edit menu back; the moves never pan. An element
   that asked for the long press (`LongPressed`) still takes it, and a
   cancel ends the selecting.
2. `text_input_client.go`, `touch_text.go`: a read-only text input's
   selection has handles. `handles` / `dragHandle` go through
   `handleClient`, which unlike `client` lets a read-only editor through;
   input methods still never see it.
3. `touch_text.go`: a container's selection that a finger made has handles
   (`containerHandles`, from `textSelectionBounds`), drawn and hit only for
   ends still in view; `dragContainerHandle` moves an end through
   `textSelectionAt`. A mouse's selection has none.

Apply to a copy of the module and point Paddock at it (do not commit the
replace):

    M=$(go env GOMODCACHE)/github.com/egoist/mygo@v0.11.2-0.20261204000232-e577a4d76f94
    cp -R "$M" /tmp/mygo && chmod -R u+w /tmp/mygo
    (cd /tmp/mygo && patch -p1 < .../docs/upstream/mygo-touch-selection.patch && go test -short ./ui/)
    (cd app && go mod edit -replace github.com/egoist/mygo=/tmp/mygo)

Checked headlessly: mygo's `./...` short tests pass with it, and in Paddock a
long press on a side answer followed by a finger move selects from
"Coordinator" to the end of the answer (only "Coordinator" without it).
Not checked: a real iPhone (the native edit menu and magnifier on show and
hide, the handles' feel, `Select text`'s editable stopgap with a Chinese
input method composing).

Until upstream has it, Paddock's "Select text" on a reply (selecttext.go)
opens it in a text input; on touch that input is editable, as the pinned
version gives a read-only one no handles (part 2 would let it be read-only).

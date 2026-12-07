# Gitloom agent rules

## UI styling

- Do not add or change backgrounds unless the user explicitly requests it.
- Keep the entire screen on the existing background (`#0F1418`): panels,
  bars, borders, padding, empty cells, and spaces between styled fields.
- Selection must not introduce a different background. Use the agreed text
  colors and bold weight only.
- Preserve the one-cell horizontal padding in the top and bottom bars.

## ANSI styling

- Field styling must not reset the row background. Reset only the attributes
  the field changes, such as foreground color and bold weight.
- A full ANSI reset (`SGR 0`, including `\x1b[m`) also clears the background.
  Nested Lip Gloss styles do not guarantee that the outer background survives.
- Do not assume that setting `.Background(...)` on a parent style makes all
  rendered cells use that background.

## Verification

- For styling changes, inspect the rendered result, not just style constants.
- Check whitespace between fields, before timestamps, and after short text.
  Check selected and unselected rows, navigation, and narrow terminal widths.
- Verify background attributes on blank cells too. Checking foreground RGB
  values or passing a build is not proof of background consistency.
- State exactly what was checked. Do not claim visual verification when only
  compilation, source inspection, or ANSI attribute checks were performed.

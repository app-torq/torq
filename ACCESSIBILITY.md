# Accessibility

torq should be usable by everyone who keeps a vehicle running, including people who use a screen reader, the
keyboard only, high zoom or a small phone screen. This file describes what the web app does today, where it
falls short, and how to report a barrier.

## Goal

The target is [WCAG 2.2](https://www.w3.org/TR/WCAG22/) level AA for the web app (the same app runs in the
browser and installed on the home screen). torq has not been audited against it by an outside party, so this is
a goal, not a claim of conformance. Barriers are treated as bugs.

## What torq does

- **Keyboard:** everything can be reached and used with the keyboard. Focused controls get a visible focus ring,
  and the end-to-end tests check that it is there.
- **Labels:** form fields have visible labels that are tied to their inputs, optional fields say so in the label,
  and buttons that only show an icon have an accessible name.
- **Dialogs** use the browser's native modal dialog: focus moves into the dialog, stays there, and Esc closes it.
- **Small screens and zoom:** pages reflow down to 360 px wide without scrolling sideways (checked by the
  end-to-end tests), and pinch zoom is never disabled. Wide tables scroll inside their own box.
- **Language:** the page language follows the user's language (English, German or Catalan), so screen readers pronounce
  the text correctly. Public vehicle links use the language the visitor picks.
- **Messages:** notices and form errors are text, not just color, and status messages are announced
  (`role="status"`). API errors are shown as translated sentences, never as codes.
- **Dates and numbers** are typed in your own format (for example DD.MM.YYYY and decimal commas), with a calendar
  button as an alternative, not a requirement.
- **No time limits** on tasks other than the session itself, and nothing flashes. Spinners are the only
  animation.
- **The history PDF is tagged** (aimed at PDF/UA): screen readers get its headings, lists and tables in reading
  order, the document's language and title, and a text alternative for the vehicle photo and the logo. Page
  footers and rules are marked as decoration and skipped.

## Known gaps

- **Dark theme only.** There is no light or high-contrast theme yet; the browser's zoom and contrast settings
  apply.
- **Some secondary text is too faint.** A few hints in small grey text are below the 4.5:1 contrast ratio for
  normal text.
- **No screen reader test yet** with NVDA, JAWS, VoiceOver or TalkBack, and no automated accessibility scan in
  the tests. Problems found that way are likely.
- The iPhone app is a separate project ([torq-ios](https://github.com/app-torq/torq-ios)) and isn't covered here.

## Reporting a barrier

Open an issue with the
[accessibility form](https://github.com/app-torq/torq/issues/new?template=accessibility.yml). Please name the
screen or task, what goes wrong, and the assistive technology, browser and device you use. English or German are
both fine.

If you'd rather not report in public, write to [hello@torq-app.tech](mailto:hello@torq-app.tech).

## For contributors

The checklist for changes to the web app:

- Use the components in `web/src/components` (`TextField`, `SelectField`, `DateField`, `Dialog`, `Button`,
  `IconButton`, …): they carry the labels, focus ring and dialog behavior. Give every `IconButton` an
  `aria-label`, and mark decorative icons `aria-hidden`.
- Don't remove the `focus-ring` class or replace a button or link with a clickable `div`.
- Don't rely on color alone: pair a colored badge or notice with text.
- Check new screens with the keyboard only and at 360 px wide; `web/e2e/v9-mobile-a11y.spec.ts` covers the main
  pages, add yours there.
- Prefer `text-zinc-400` or lighter for small text on the dark background; `text-zinc-500` is below 4.5:1.
- Every visible text, including `aria-label`s, needs English, German and Catalan translations.

// A small parser for the Markdown subset torq renders in notes (#147) when
// the operator turns it on. It returns a plain tree that RichText turns into
// React elements, never HTML, so nothing a user types can become markup.
//
// Inline: **bold** / __bold__, *italic* / _italic_, ~~strikethrough~~ and
// `code`, with backslash escapes. Blocks: paragraphs (single newlines stay
// line breaks), bulleted and numbered lists with one nested level, and
// ``` fenced code blocks. Everything else (headings, links, images, HTML,
// tables, quotes) stays literal text.

/** Inline content of a paragraph or list item. */
export type MdInline =
  | { type: 'text'; text: string }
  | { type: 'code'; text: string }
  | { type: 'strong' | 'em' | 'del'; children: MdInline[] }

export interface MdListItem {
  children: MdInline[]
  /** Nested lists, one level deep. */
  lists: MdList[]
}

export interface MdList {
  type: 'list'
  ordered: boolean
  /** First number of an ordered list; 1 for bulleted lists. */
  start: number
  items: MdListItem[]
}

export type MdBlock =
  | { type: 'paragraph'; children: MdInline[] }
  | { type: 'code'; text: string }
  | MdList

const fenceOpen = /^ {0,3}(`{3,})[^`]*$/
const listItem = /^( *)([-*+]|(\d{1,9})[.)])[ \t]+(.*)$/
const escapable = new Set(['\\', '*', '_', '~', '`', '-', '+', '.', ')'])
const wordChar = /[\p{L}\p{N}]/u

interface ItemLine {
  indent: number
  ordered: boolean
  start: number
  text: string
}

function parseItemLine(line: string): ItemLine | null {
  const m = listItem.exec(line)
  if (!m) return null
  const [, spaces = '', , num, text = ''] = m
  return { indent: spaces.length, ordered: num !== undefined, start: num === undefined ? 1 : Number(num), text }
}

function isBlank(line: string): boolean {
  return line.trim() === ''
}

/** Parses text into blocks. */
export function parseMarkdown(text: string): MdBlock[] {
  const lines = text.replace(/\r\n?/g, '\n').split('\n')
  const blocks: MdBlock[] = []
  let i = 0
  while (i < lines.length) {
    const line = lines[i] ?? ''
    if (isBlank(line)) {
      i++
      continue
    }
    const fence = fenceOpen.exec(line)
    if (fence) {
      const close = new RegExp(`^ {0,3}\`{${String(fence[1]?.length ?? 3)},}\\s*$`)
      const body: string[] = []
      i++
      while (i < lines.length && !close.test(lines[i] ?? '')) {
        body.push(lines[i] ?? '')
        i++
      }
      i++ // the closing fence, or past the end when it is missing
      blocks.push({ type: 'code', text: body.join('\n') })
      continue
    }
    const item = parseItemLine(line)
    if (item && item.indent < 2) {
      i = parseList(lines, i, item, blocks)
      continue
    }
    const para: string[] = [line]
    i++
    while (i < lines.length) {
      const next = lines[i] ?? ''
      if (isBlank(next) || fenceOpen.test(next) || startsList(next)) break
      para.push(next)
      i++
    }
    blocks.push({ type: 'paragraph', children: parseInline(para.join('\n')) })
  }
  return blocks
}

/** A line that may interrupt a paragraph: a bullet, or a numbered item starting at 1. */
function startsList(line: string): boolean {
  const item = parseItemLine(line)
  return item !== null && item.indent < 2 && (!item.ordered || item.start === 1)
}

/** Reads one top-level list starting at line i, appends it and returns the next line index. */
function parseList(lines: string[], i: number, first: ItemLine, blocks: MdBlock[]): number {
  const list: MdList = { type: 'list', ordered: first.ordered, start: first.start, items: [] }
  // Raw text per item and per nested item, parsed inline once complete.
  const raw: { text: string; nested: { list: MdList; texts: string[] }[] }[] = []
  while (i < lines.length) {
    const line = lines[i] ?? ''
    if (isBlank(line)) {
      // A blank line ends the list unless another item of the same kind follows.
      let j = i
      while (j < lines.length && isBlank(lines[j] ?? '')) j++
      const next = j < lines.length ? parseItemLine(lines[j] ?? '') : null
      if (!next || (next.indent < 2 && next.ordered !== list.ordered)) break
      i = j
      continue
    }
    if (fenceOpen.test(line)) break
    const item = parseItemLine(line)
    const last = raw[raw.length - 1]
    if (item && item.indent < 2) {
      if (item.ordered !== list.ordered) break
      raw.push({ text: item.text, nested: [] })
    } else if (item && last) {
      // Indented item: nested under the last item; deeper levels join this one.
      let sub = last.nested[last.nested.length - 1]
      if (!sub || sub.list.ordered !== item.ordered) {
        sub = { list: { type: 'list', ordered: item.ordered, start: item.start, items: [] }, texts: [] }
        last.nested.push(sub)
      }
      sub.texts.push(item.text)
    } else if (last && /^ {2,}/.test(line)) {
      // Indented continuation line: a line break inside the last (nested) item.
      const sub = last.nested[last.nested.length - 1]
      const trimmed = line.trimStart()
      const at = sub ? sub.texts.length - 1 : -1
      if (sub && at >= 0) sub.texts[at] = `${sub.texts[at] ?? ''}\n${trimmed}`
      else last.text += `\n${trimmed}`
    } else {
      break
    }
    i++
  }
  for (const r of raw) {
    const lists = r.nested.map(({ list: sub, texts }) => ({
      ...sub,
      items: texts.map((t) => ({ children: parseInline(t), lists: [] })),
    }))
    list.items.push({ children: parseInline(r.text), lists })
  }
  blocks.push(list)
  return i
}

function runLength(s: string, at: number): number {
  const c = s[at]
  let n = 0
  while (s[at + n] === c) n++
  return n
}

/**
 * End index (exclusive) of the code span opened by the backtick run of length
 * n at i, or -1. unclosed maps a run length to the earliest position from
 * which no closing run of that length exists, so unclosed runs scan once.
 */
function codeSpanEnd(s: string, i: number, n: number, unclosed: Map<number, number>): number {
  const known = unclosed.get(n)
  if (known !== undefined && i >= known) return -1
  let j = i + n
  while (j < s.length) {
    if (s[j] === '`') {
      const m = runLength(s, j)
      if (m === n) return j + m
      j += m
    } else {
      j++
    }
  }
  unclosed.set(n, i)
  return -1
}

function isSpace(c: string | undefined): boolean {
  return c === undefined || /\s/.test(c)
}

function isWord(c: string | undefined): boolean {
  return c !== undefined && wordChar.test(c)
}

/** Whether the delimiter run of length n at i can open emphasis. */
function canOpen(s: string, i: number, n: number): boolean {
  const c = s[i]
  if (isSpace(s[i + n])) return false
  if (c === '_' && isWord(s[i - 1])) return false
  if (c === '~') return n === 2
  return n <= 3
}

/** Whether the delimiter run of length n at j can close emphasis. */
function canClose(s: string, j: number, n: number): boolean {
  if (isSpace(s[j - 1])) return false
  if (s[j] === '_' && isWord(s[j + n])) return false
  return true
}

function wrap(c: string, n: number, children: MdInline[]): MdInline {
  if (c === '~') return { type: 'del', children }
  if (n === 1) return { type: 'em', children }
  if (n === 2) return { type: 'strong', children }
  return { type: 'strong', children: [{ type: 'em', children }] }
}

type Token =
  | { kind: 'text'; text: string }
  | { kind: 'code'; text: string }
  /** A run of *, _ or ~; pair is the index of the matching run, or -1 when it stays literal. */
  | { kind: 'delim'; text: string; pair: number }

/**
 * Splits s into text, code spans and delimiter runs, and pairs the runs: a
 * closing run matches the nearest still open run of the same character and
 * length, and runs opened in between stay literal (so pairs never cross).
 * Open runs are kept per character and length, which makes this one linear
 * pass however the markers are arranged.
 */
function tokenize(s: string): Token[] {
  const tokens: Token[] = []
  const open: { at: number; key: string }[] = []
  const openByKey = new Map<string, number[]>()
  const unclosed = new Map<number, number>()
  let i = 0
  while (i < s.length) {
    const ch = s[i] ?? ''
    if (ch === '\\' && escapable.has(s[i + 1] ?? '')) {
      tokens.push({ kind: 'text', text: s[i + 1] ?? '' })
      i += 2
      continue
    }
    if (ch === '`') {
      const n = runLength(s, i)
      const end = codeSpanEnd(s, i, n, unclosed)
      if (end === -1) {
        tokens.push({ kind: 'text', text: s.slice(i, i + n) })
        i += n
        continue
      }
      let code = s.slice(i + n, end - n)
      if (code.length > 2 && code.startsWith(' ') && code.endsWith(' ') && code.trim() !== '') code = code.slice(1, -1)
      tokens.push({ kind: 'code', text: code })
      i = end
      continue
    }
    if (ch === '*' || ch === '_' || ch === '~') {
      const n = runLength(s, i)
      const key = ch + String(n)
      const at = tokens.length
      const token: Token = { kind: 'delim', text: s.slice(i, i + n), pair: -1 }
      tokens.push(token)
      const candidates = openByKey.get(key)
      const opener = candidates?.[candidates.length - 1]
      if (opener !== undefined && canClose(s, i, n)) {
        // Runs opened after the matching one can no longer close: drop them.
        for (let top = open.pop(); top && top.at !== opener; top = open.pop()) openByKey.get(top.key)?.pop()
        candidates?.pop()
        token.pair = opener
        const match = tokens[opener]
        if (match?.kind === 'delim') match.pair = at
      } else if (canOpen(s, i, n)) {
        open.push({ at, key })
        if (candidates) candidates.push(at)
        else openByKey.set(key, [at])
      }
      i += n
      continue
    }
    let j = i + 1
    while (j < s.length && !'\\`*_~'.includes(s[j] ?? '')) j++
    tokens.push({ kind: 'text', text: s.slice(i, j) })
    i = j
  }
  return tokens
}

/** Parses inline formatting; unmatched markers stay literal. */
export function parseInline(s: string): MdInline[] {
  const root: MdInline[] = []
  // Open elements, innermost last; built without recursion so deep nesting is safe.
  const frames: { children: MdInline[]; ch: string; n: number }[] = []
  let children = root
  let text = ''
  const flush = () => {
    if (text !== '') children.push({ type: 'text', text })
    text = ''
  }
  const tokens = tokenize(s)
  tokens.forEach((token, at) => {
    if (token.kind === 'text') {
      text += token.text
    } else if (token.kind === 'code') {
      flush()
      children.push({ type: 'code', text: token.text })
    } else if (token.pair > at) {
      flush()
      children = []
      frames.push({ children, ch: token.text[0] ?? '', n: token.text.length })
    } else if (token.pair !== -1) {
      flush()
      const frame = frames.pop()
      const parent = frames[frames.length - 1]
      children = parent ? parent.children : root
      if (frame) children.push(wrap(frame.ch, frame.n, frame.children))
    } else {
      text += token.text
    }
  })
  flush()
  return root
}

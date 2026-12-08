import { describe, expect, it } from 'vitest'
import { parseInline, parseMarkdown, type MdInline } from './markdown'

const text = (t: string): MdInline => ({ type: 'text', text: t })

describe('parseInline', () => {
  it('reads bold, italic, strikethrough and code', () => {
    expect(parseInline('**a** __b__ *c* _d_ ~~e~~ `f`')).toEqual([
      { type: 'strong', children: [text('a')] }, text(' '),
      { type: 'strong', children: [text('b')] }, text(' '),
      { type: 'em', children: [text('c')] }, text(' '),
      { type: 'em', children: [text('d')] }, text(' '),
      { type: 'del', children: [text('e')] }, text(' '),
      { type: 'code', text: 'f' },
    ])
  })

  it('nests emphasis', () => {
    expect(parseInline('*a **b** c*')).toEqual([
      { type: 'em', children: [text('a '), { type: 'strong', children: [text('b')] }, text(' c')] },
    ])
    expect(parseInline('**a *b* ~~c~~**')).toEqual([
      { type: 'strong', children: [text('a '), { type: 'em', children: [text('b')] }, text(' '), { type: 'del', children: [text('c')] }] },
    ])
    expect(parseInline('***x***')).toEqual([{ type: 'strong', children: [{ type: 'em', children: [text('x')] }] }])
  })

  it('leaves unmatched markers literal', () => {
    expect(parseInline('**open')).toEqual([text('**open')])
    expect(parseInline('a * b * c')).toEqual([text('a * b * c')])
    expect(parseInline('~single~ and ~~open')).toEqual([text('~single~ and ~~open')])
    expect(parseInline('`unclosed')).toEqual([text('`unclosed')])
    expect(parseInline('** spaced**')).toEqual([text('** spaced**')])
  })

  it('keeps underscores inside words plain', () => {
    expect(parseInline('set engine_oil_level and _this_')).toEqual([
      text('set engine_oil_level and '),
      { type: 'em', children: [text('this')] },
    ])
    expect(parseInline('snake_case_name')).toEqual([text('snake_case_name')])
  })

  it('does not format inside code', () => {
    expect(parseInline('`**x** _y_`')).toEqual([{ type: 'code', text: '**x** _y_' }])
    expect(parseInline('*a `*` b*')).toEqual([{ type: 'em', children: [text('a '), { type: 'code', text: '*' }, text(' b')] }])
    expect(parseInline('`` a`b ``')).toEqual([{ type: 'code', text: 'a`b' }])
  })

  it('honours backslash escapes', () => {
    expect(parseInline('\\*not\\* \\_x\\_ \\~\\~y\\~\\~ \\`z\\` a\\\\b')).toEqual([text('*not* _x_ ~~y~~ `z` a\\b')])
    expect(parseInline('C:\\temp')).toEqual([text('C:\\temp')])
  })

  it('keeps HTML as text', () => {
    expect(parseInline('<script>alert(1)</script> <b>x</b>')).toEqual([text('<script>alert(1)</script> <b>x</b>')])
  })

  it('stays fast on unclosed alternating markers', () => {
    const s = '*a **b '.repeat(2000)
    const start = Date.now()
    expect(parseInline(s)).toEqual([text(s)])
    expect(Date.now() - start).toBeLessThan(500)
  })

  it('closes on the nearest open marker of the same kind', () => {
    expect(parseInline('*a *b*')).toEqual([text('*a '), { type: 'em', children: [text('b')] }])
    expect(parseInline('**a *b**')).toEqual([{ type: 'strong', children: [text('a *b')] }])
  })

  it('handles deep nesting without recursion', () => {
    const depth = 2000
    const s = '*a **b '.repeat(depth / 2) + 'x' + ' b** a*'.repeat(depth / 2)
    const start = Date.now()
    let nodes = parseInline(s)
    for (let level = 0; level < depth; level++) {
      const node = nodes.find((n) => n.type !== 'text')
      expect(node?.type).toBe(level % 2 === 0 ? 'em' : 'strong')
      nodes = node && 'children' in node ? node.children : []
    }
    expect(nodes).toEqual([text('b x b')])
    expect(Date.now() - start).toBeLessThan(500)
  })
})

describe('parseMarkdown performance', () => {
  it('parses 10,000 characters of mixed notes fast', () => {
    const chunk = [
      'Changed **engine oil** (5W-30, *4.2 l*) and the `oil_filter`; ~~old~~ new torque_spec 25 Nm.',
      '- drained at 80 °C',
      '- checked _brake pads_: 6 mm, ok',
      '  - rear **left** worn *slightly',
      '1. cleaned ** stray markers __ and ` ticks',
      '',
      '```',
      'P0420 **catalyst** below threshold',
      '```',
      '',
    ].join('\n')
    const s = chunk.repeat(Math.ceil(10_000 / chunk.length)).slice(0, 10_000)
    const start = Date.now()
    const blocks = parseMarkdown(s)
    expect(Date.now() - start).toBeLessThan(500)
    expect(blocks.length).toBeGreaterThan(100)
  })
})

describe('parseMarkdown', () => {
  it('splits paragraphs on blank lines and keeps single newlines', () => {
    expect(parseMarkdown('line one\nline two\n\n\nnext')).toEqual([
      { type: 'paragraph', children: [text('line one\nline two')] },
      { type: 'paragraph', children: [text('next')] },
    ])
  })

  it('reads bulleted lists with any marker', () => {
    expect(parseMarkdown('- a\n* **b**\n+ c')).toEqual([
      {
        type: 'list', ordered: false, start: 1,
        items: [
          { children: [text('a')], lists: [] },
          { children: [{ type: 'strong', children: [text('b')] }], lists: [] },
          { children: [text('c')], lists: [] },
        ],
      },
    ])
  })

  it('keeps the start number of numbered lists', () => {
    expect(parseMarkdown('3. three\n4) four')).toEqual([
      { type: 'list', ordered: true, start: 3, items: [{ children: [text('three')], lists: [] }, { children: [text('four')], lists: [] }] },
    ])
  })

  it('nests one level by indentation', () => {
    expect(parseMarkdown('- a\n  - a1\n    - a2\n  1. n\n- b\n  more b')).toEqual([
      {
        type: 'list', ordered: false, start: 1,
        items: [
          {
            children: [text('a')],
            lists: [
              { type: 'list', ordered: false, start: 1, items: [{ children: [text('a1')], lists: [] }, { children: [text('a2')], lists: [] }] },
              { type: 'list', ordered: true, start: 1, items: [{ children: [text('n')], lists: [] }] },
            ],
          },
          { children: [text('b\nmore b')], lists: [] },
        ],
      },
    ])
  })

  it('mixes paragraphs and lists', () => {
    expect(parseMarkdown('Checked:\n- brakes\n- tyres\nAll good.\n\n1. first\n\n2. second\n\nDone')).toEqual([
      { type: 'paragraph', children: [text('Checked:')] },
      { type: 'list', ordered: false, start: 1, items: [{ children: [text('brakes')], lists: [] }, { children: [text('tyres')], lists: [] }] },
      { type: 'paragraph', children: [text('All good.')] },
      { type: 'list', ordered: true, start: 1, items: [{ children: [text('first')], lists: [] }, { children: [text('second')], lists: [] }] },
      { type: 'paragraph', children: [text('Done')] },
    ])
  })

  it('does not start a list mid-paragraph on a number other than 1', () => {
    expect(parseMarkdown('Changed on\n12. May')).toEqual([{ type: 'paragraph', children: [text('Changed on\n12. May')] }])
  })

  it('keeps fenced code verbatim', () => {
    expect(parseMarkdown('before\n```ini\n  **x** <b>\n\n  y_z\n```\nafter')).toEqual([
      { type: 'paragraph', children: [text('before')] },
      { type: 'code', text: '  **x** <b>\n\n  y_z' },
      { type: 'paragraph', children: [text('after')] },
    ])
    expect(parseMarkdown('```\nopen')).toEqual([{ type: 'code', text: 'open' }])
  })

  it('leaves headings, links, quotes and tables as text', () => {
    const src = '# Title\n[link](http://x) ![i](y)\n> quote\n| a | b |'
    expect(parseMarkdown(src)).toEqual([{ type: 'paragraph', children: [text(src)] }])
  })

  it('handles Windows line endings and empty text', () => {
    expect(parseMarkdown('a\r\n\r\nb')).toEqual([
      { type: 'paragraph', children: [text('a')] },
      { type: 'paragraph', children: [text('b')] },
    ])
    expect(parseMarkdown('')).toEqual([])
  })
})

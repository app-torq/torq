import { describe, expect, it } from 'vitest'
import { renderWithApp, testSession } from '../test/render'
import type { Session } from '../app/session'
import { RichText } from './RichText'

const markdownOn: Session = { ...testSession, instance: { ...testSession.instance, markdown: true } }

describe('RichText', () => {
  it('shows the text as typed when Markdown is off', () => {
    const { container } = renderWithApp(<RichText text={'**bold**\n- item'} className="text-sm" />)
    const p = container.querySelector('p')
    expect(p?.textContent).toBe('**bold**\n- item')
    expect(p).toHaveClass('whitespace-pre-wrap', 'break-words', 'text-sm')
    expect(container.querySelector('strong')).toBeNull()
  })

  it('renders the subset as elements when Markdown is on', () => {
    const src = 'Did **this** and *that*, ~~not~~ `x`\n\n- one\n- two\n\n3. c\n\n```\n<b>raw</b>\n```\n<script>alert(1)</script>'
    const { container } = renderWithApp(<RichText text={src} />, markdownOn)
    expect(container.querySelector('strong')?.textContent).toBe('this')
    expect(container.querySelector('em')?.textContent).toBe('that')
    expect(container.querySelector('del')?.textContent).toBe('not')
    expect(container.querySelector('p code')?.textContent).toBe('x')
    expect(container.querySelectorAll('ul > li')).toHaveLength(2)
    expect(container.querySelector('ol')).toHaveAttribute('start', '3')
    expect(container.querySelector('pre')?.textContent).toBe('<b>raw</b>')
    expect(container.querySelector('pre')).toHaveClass('overflow-x-auto')
    expect(container.querySelector('b')).toBeNull()
    expect(container.querySelector('script')).toBeNull()
    expect(container.textContent).toContain('<script>alert(1)</script>')
  })

  it('stays inline for a single paragraph', () => {
    const { container } = renderWithApp(<div>{'Label: '}<RichText text="**x**" inline /></div>, markdownOn)
    expect(container.querySelector('div > span > strong')?.textContent).toBe('x')
  })
})

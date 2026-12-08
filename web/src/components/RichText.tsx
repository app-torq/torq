import { useContext, useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { SessionContext } from '../app/session'
import { useServerInfo } from '../app/branding'
import { parseMarkdown, type MdBlock, type MdInline, type MdList } from '../lib/markdown'

/**
 * Whether notes render as Markdown (#147): from the session when signed in,
 * else from GET /instance. False while unknown, so text shows plain.
 */
export function useMarkdown(): boolean {
  const session = useContext(SessionContext)
  const info = useServerInfo(!session)
  return (session ? session.instance.markdown : info.data?.markdown) === true
}

/** The hint under a text area whose text renders as Markdown, or undefined when it is off. */
export function useMarkdownHint(): string | undefined {
  const { t } = useTranslation('common')
  return useMarkdown() ? t('markdownHint') : undefined
}

interface RichTextProps {
  text: string
  /** Visual classes from the call site (margins, colour, size). */
  className?: string
  /** Flows inside a line (after a label): a span in plain mode, and inline when the text is a single paragraph. */
  inline?: boolean
}

const codeSpanClass = 'rounded bg-zinc-800 px-1 py-0.5 font-mono text-[0.9em] text-zinc-100 print:bg-transparent print:text-black'
const codeBlockClass =
  'overflow-x-auto rounded-md border border-zinc-800 bg-zinc-950 p-3 font-mono text-xs text-zinc-200 print:border-gray-400 print:bg-white print:text-black'

/**
 * A note or long text field. With Markdown on for the instance it renders
 * the supported subset as React elements (never HTML); otherwise the text
 * as typed, keeping its line breaks.
 */
export function RichText({ text, className = '', inline = false }: RichTextProps) {
  const markdown = useMarkdown()
  const blocks = useMemo(() => (markdown ? parseMarkdown(text) : null), [markdown, text])
  if (!blocks) {
    const Tag = inline ? 'span' : 'p'
    return <Tag className={`whitespace-pre-wrap break-words ${className}`}>{text}</Tag>
  }
  const only = blocks[0]
  if (inline && blocks.length === 1 && only?.type === 'paragraph') {
    return <span className={`whitespace-pre-wrap break-words ${className}`}>{renderInline(only.children)}</span>
  }
  return <div className={`space-y-2 break-words ${className}`}>{blocks.map(renderBlock)}</div>
}

function renderBlock(block: MdBlock, key: number): ReactNode {
  switch (block.type) {
    case 'paragraph':
      return <p key={key} className="whitespace-pre-wrap">{renderInline(block.children)}</p>
    case 'code':
      return <pre key={key} className={codeBlockClass}><code>{block.text}</code></pre>
    case 'list':
      return renderList(block, key, false)
  }
}

function renderList(list: MdList, key: number, nested: boolean): ReactNode {
  const items = list.items.map((item, i) => (
    <li key={i} className="whitespace-pre-wrap">
      {renderInline(item.children)}
      {item.lists.map((sub, j) => renderList(sub, j, true))}
    </li>
  ))
  const spacing = nested ? 'mt-0.5' : ''
  if (list.ordered) {
    return <ol key={key} start={list.start === 1 ? undefined : list.start} className={`list-decimal space-y-0.5 pl-5 ${spacing}`}>{items}</ol>
  }
  return <ul key={key} className={`space-y-0.5 pl-5 ${nested ? 'list-[circle]' : 'list-disc'} ${spacing}`}>{items}</ul>
}

function renderInline(nodes: MdInline[]): ReactNode[] {
  return nodes.map((node, i) => {
    switch (node.type) {
      case 'text':
        return node.text
      case 'code':
        return <code key={i} className={codeSpanClass}>{node.text}</code>
      case 'strong':
        return <strong key={i} className="font-semibold">{renderInline(node.children)}</strong>
      case 'em':
        return <em key={i}>{renderInline(node.children)}</em>
      case 'del':
        return <del key={i}>{renderInline(node.children)}</del>
    }
  })
}

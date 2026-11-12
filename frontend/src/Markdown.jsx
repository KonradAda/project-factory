import React, { useMemo } from 'react'
import { marked } from 'marked'
import DOMPurify from 'dompurify'

marked.setOptions({ gfm: true, breaks: true })

// Markdown – renderuje tekst MD (nagłówki, listy, tabele, kod, checkboxy) jako bezpieczny HTML.
export default function Markdown({ text, className = '' }) {
  const html = useMemo(() => {
    const raw = marked.parse(text || '')
    const clean = DOMPurify.sanitize(raw)
    // linki otwieraj w nowej karcie
    return clean.replace(/<a /g, '<a target="_blank" rel="noopener noreferrer" ')
  }, [text])
  return <div className={`md ${className}`} dangerouslySetInnerHTML={{ __html: html }} />
}

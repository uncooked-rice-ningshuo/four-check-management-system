// The DOCX renderer turns a footer line with tabs into a borderless 3-column
// table (left / center / right). Previews must follow the same rule, otherwise
// a tab only renders as a small gap and the page number stays on the left.
export function FooterLines({ text }: { text: string }) {
  return <>{text.split('\n').map((line, index) => {
    if (!line.includes('\t')) return <div key={index}>{line || '\u00a0'}</div>
    const parts = line.split('\t')
    const segments = parts.length === 2 ? [parts[0], '', parts[1]] : parts
    return <div className="report-document-footer-sides" key={index}>
      {segments.map((segment, position) => <span key={position}>{segment || '\u00a0'}</span>)}
    </div>
  })}</>
}

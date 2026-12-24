/*
 * The Markdown of the legal documents, turned into data. They use a small, fixed
 * subset (config/legal/README.md): one quoted banner, headings, paragraphs, flat lists
 * and bold text. Nothing in them is ever interpreted as HTML, so a document cannot
 * carry markup or a script into the page.
 */
export type Inline = { text: string; bold: boolean };

export type Block =
  | { kind: 'banner'; content: Inline[] }
  | { kind: 'title'; text: string }
  | { kind: 'heading'; id: string; text: string }
  | { kind: 'paragraph'; content: Inline[] }
  /** "[For counsel: …]": a question for the lawyer, not part of the terms. */
  | { kind: 'counsel'; text: string }
  | { kind: 'list'; items: Inline[][] };

function inline(text: string): Inline[] {
  return text
    .split(/(\*\*[^*]+\*\*)/)
    .filter((part) => part !== '')
    .map((part) =>
      part.startsWith('**') && part.endsWith('**')
        ? { text: part.slice(2, -2), bold: true }
        : { text: part, bold: false },
    );
}

const headingId = (text: string) =>
  text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '');

export function parseLegalMarkdown(source: string): Block[] {
  const blocks: Block[] = [];
  for (const chunk of source.replace(/\r\n/g, '\n').split(/\n{2,}/)) {
    const text = chunk.trim();
    if (text === '') continue;
    if (text.startsWith('> ')) {
      blocks.push({ kind: 'banner', content: inline(text.replace(/^> ?/gm, '')) });
    } else if (text.startsWith('# ')) {
      blocks.push({ kind: 'title', text: text.slice(2) });
    } else if (text.startsWith('## ')) {
      const heading = text.slice(3);
      blocks.push({ kind: 'heading', id: headingId(heading), text: heading });
    } else if (text.startsWith('[For counsel:')) {
      blocks.push({
        kind: 'counsel',
        text: text.replace(/^\[For counsel:\s*/, '').replace(/\]$/, ''),
      });
    } else if (text.startsWith('- ')) {
      blocks.push({
        kind: 'list',
        items: text.split(/\n(?=- )/).map((item) => inline(item.slice(2).replace(/\n\s*/g, ' '))),
      });
    } else {
      blocks.push({ kind: 'paragraph', content: inline(text.replace(/\n/g, ' ')) });
    }
  }
  return blocks;
}

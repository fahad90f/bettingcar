import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { legalDocuments } from '@/config/market';
import { parseLegalMarkdown } from './legal-markdown';

describe('legal documents', () => {
  it.each(legalDocuments.map((document) => [document.title, document.file] as const))(
    'reads every part of %s',
    (title, file) => {
      const source = readFileSync(path.join(process.cwd(), '../config', file), 'utf8');
      const blocks = parseLegalMarkdown(source);
      expect(blocks[0]?.kind).toBe('banner');
      expect(blocks[1]).toEqual({ kind: 'title', text: title });
      // Nothing is lost and no Markdown is left over.
      const words = (text: string) => text.replace(/[^\p{L}\p{N}]+/gu, '');
      const rendered = blocks
        .map((block) => {
          switch (block.kind) {
            case 'list':
              return block.items
                .flat()
                .map((part) => part.text)
                .join('');
            case 'banner':
            case 'paragraph':
              return block.content.map((part) => part.text).join('');
            case 'counsel':
              return `For counsel${block.text}`;
            default:
              return block.text;
          }
        })
        .join('');
      expect(words(rendered)).toBe(words(source));
      expect(rendered).not.toMatch(/\*\*|^#/m);
    },
  );

  it('treats markup as text', () => {
    expect(parseLegalMarkdown('Hello <script>alert(1)</script>')).toEqual([
      { kind: 'paragraph', content: [{ text: 'Hello <script>alert(1)</script>', bold: false }] },
    ]);
  });
});

import React from 'react';

// Lightweight markdown renderer for LLM output (Smart Advisor). Supports the
// subset the advisor prompt requests — headings, bold, inline/fenced code,
// ordered/unordered lists, tables, horizontal rules — without adding a
// dependency or using dangerouslySetInnerHTML (React escapes all text).

function renderInline(text: string, keyPrefix: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const codeParts = text.split(/(`[^`]+`)/g);
  codeParts.forEach((part, i) => {
    if (part.startsWith('`') && part.endsWith('`') && part.length > 2) {
      nodes.push(
        <code key={`${keyPrefix}-c${i}`} className="px-1.5 py-0.5 rounded bg-gray-700/80 text-amber-300 text-[0.9em] font-mono">
          {part.slice(1, -1)}
        </code>
      );
      return;
    }
    const boldParts = part.split(/(\*\*[^*]+\*\*)/g);
    boldParts.forEach((bp, j) => {
      if (bp.startsWith('**') && bp.endsWith('**') && bp.length > 4) {
        nodes.push(
          <strong key={`${keyPrefix}-b${i}-${j}`} className="font-semibold text-white">
            {bp.slice(2, -2)}
          </strong>
        );
      } else if (bp) {
        nodes.push(bp);
      }
    });
  });
  return nodes;
}

// headingColor maps heading text to a Tailwind text color class based on
// content keywords so critical/warning/action sections stand out visually.
function headingColor(text: string): string {
  const t = text.toLowerCase();
  if (/critical|urgent|immediate|failure|error|alert/.test(t)) return 'text-red-300';
  if (/warning|risk|concern|degradat|unstable/.test(t)) return 'text-yellow-300';
  if (/action|fix|recommend|solution|remedy|resolve/.test(t)) return 'text-green-300';
  if (/predict|forecast|time-to|trend|impact/.test(t)) return 'text-orange-300';
  if (/summary|overall|score|overview/.test(t)) return 'text-blue-300';
  if (/config|tuning|variable|setting/.test(t)) return 'text-purple-300';
  return 'text-blue-200';
}

// severityStyle returns bg + border + text classes for ordered list items.
function severityStyle(text: string): { border: string; bg: string; label: string } {
  if (/\[critical\]/i.test(text)) return { border: 'border-red-500/60', bg: 'bg-red-900/20', label: 'text-red-200' };
  if (/\[high\]/i.test(text)) return { border: 'border-orange-500/50', bg: 'bg-orange-900/15', label: 'text-orange-200' };
  if (/\[medium\]/i.test(text)) return { border: 'border-yellow-500/40', bg: 'bg-yellow-900/10', label: 'text-yellow-100' };
  if (/\[low\]/i.test(text)) return { border: 'border-gray-600/50', bg: 'bg-gray-800/40', label: 'text-gray-200' };
  return { border: 'border-gray-700/40', bg: 'bg-gray-800/30', label: 'text-gray-200' };
}

interface Block {
  type: 'h1' | 'h2' | 'h3' | 'p' | 'ul' | 'ol' | 'table' | 'code' | 'hr';
  lines: string[];
}

function parseBlocks(md: string): Block[] {
  const blocks: Block[] = [];
  const lines = md.replace(/\r\n/g, '\n').split('\n');
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();

    if (!trimmed) { i++; continue; }

    if (trimmed.startsWith('```')) {
      const code: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) { code.push(lines[i]); i++; }
      i++;
      blocks.push({ type: 'code', lines: code });
      continue;
    }
    if (/^---+$/.test(trimmed) || /^\*\*\*+$/.test(trimmed)) { blocks.push({ type: 'hr', lines: [] }); i++; continue; }
    if (trimmed.startsWith('### ')) { blocks.push({ type: 'h3', lines: [trimmed.slice(4)] }); i++; continue; }
    if (trimmed.startsWith('## ')) { blocks.push({ type: 'h2', lines: [trimmed.slice(3)] }); i++; continue; }
    if (trimmed.startsWith('# ')) { blocks.push({ type: 'h1', lines: [trimmed.slice(2)] }); i++; continue; }

    if (trimmed.startsWith('|') && trimmed.endsWith('|')) {
      const rows: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('|')) { rows.push(lines[i].trim()); i++; }
      blocks.push({ type: 'table', lines: rows });
      continue;
    }

    if (/^[-*]\s+/.test(trimmed)) {
      const items: string[] = [];
      while (i < lines.length && (/^\s*[-*]\s+/.test(lines[i]) || /^\s{2,}\S/.test(lines[i]))) {
        items.push(lines[i]); i++;
      }
      blocks.push({ type: 'ul', lines: items });
      continue;
    }
    if (/^\d+[.)]\s+/.test(trimmed)) {
      const items: string[] = [];
      while (i < lines.length && (/^\s*\d+[.)]\s+/.test(lines[i]) || /^\s{2,}\S/.test(lines[i]))) {
        items.push(lines[i]); i++;
      }
      blocks.push({ type: 'ol', lines: items });
      continue;
    }

    const para: string[] = [trimmed];
    i++;
    while (i < lines.length && lines[i].trim() && !/^([#|`]|[-*]\s|\d+[.)]\s|---)/.test(lines[i].trim())) {
      para.push(lines[i].trim()); i++;
    }
    blocks.push({ type: 'p', lines: para });
  }
  return blocks;
}

function groupListItems(lines: string[], marker: RegExp): string[][] {
  const items: string[][] = [];
  for (const line of lines) {
    if (marker.test(line.trim()) && !/^\s{2,}/.test(line)) {
      items.push([line.trim().replace(marker, '')]);
    } else if (items.length > 0) {
      items[items.length - 1].push(line.trim().replace(marker, ''));
    } else {
      items.push([line.trim().replace(marker, '')]);
    }
  }
  return items;
}

function Table({ rows }: { rows: string[] }) {
  const cells = rows
    .filter((r) => !/^\|[\s:|-]+\|$/.test(r))
    .map((r) => r.slice(1, -1).split('|').map((c) => c.trim()));
  if (cells.length === 0) return null;
  const [head, ...body] = cells;
  return (
    <div className="overflow-x-auto my-3">
      <table className="text-sm border-collapse w-full">
        <thead>
          <tr>
            {head.map((c, i) => (
              <th key={i} className="text-left px-3 py-2 bg-gray-700/70 text-gray-100 font-semibold border border-gray-600 first:rounded-tl last:rounded-tr">
                {renderInline(c, `th${i}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {body.map((row, ri) => (
            <tr key={ri} className="odd:bg-gray-800/40 hover:bg-gray-700/30 transition-colors">
              {row.map((c, ci) => (
                <td key={ci} className="px-3 py-2 border border-gray-700/60 text-gray-200 align-top text-sm">
                  {renderInline(c, `td${ri}-${ci}`)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export const Markdown: React.FC<{ text: string }> = ({ text }) => {
  const blocks = parseBlocks(text);
  return (
    <div className="text-base leading-relaxed text-gray-100 space-y-0.5">
      {blocks.map((b, idx) => {
        switch (b.type) {
          case 'h1':
          case 'h2': {
            const color = headingColor(b.lines[0]);
            return (
              <h3 key={idx} className={`text-lg font-bold ${color} mt-6 mb-2 pb-1.5 border-b border-gray-700/60 first:mt-0 flex items-center gap-2`}>
                <span className={`h-3 w-1 rounded-full opacity-80 flex-shrink-0 ${color.replace('text-', 'bg-')}`} />
                {renderInline(b.lines[0], `h${idx}`)}
              </h3>
            );
          }
          case 'h3': {
            const color = headingColor(b.lines[0]);
            return (
              <h4 key={idx} className={`text-base font-semibold ${color} mt-4 mb-1.5 first:mt-0`}>
                {renderInline(b.lines[0], `h${idx}`)}
              </h4>
            );
          }
          case 'hr':
            return <hr key={idx} className="my-4 border-gray-700" />;
          case 'code':
            return (
              <pre key={idx} className="my-3 p-4 rounded-lg bg-gray-950/80 border border-gray-700/60 text-sm font-mono text-emerald-300 overflow-x-auto whitespace-pre shadow-inner">
                {b.lines.join('\n')}
              </pre>
            );
          case 'table':
            return <Table key={idx} rows={b.lines} />;
          case 'ul':
            return (
              <ul key={idx} className="my-2 space-y-1.5 pl-1">
                {groupListItems(b.lines, /^[-*]\s+/).map((item, ii) => (
                  <li key={ii} className="flex gap-2.5 text-gray-200">
                    <span className="text-blue-400 select-none mt-1 flex-shrink-0">•</span>
                    <span className="leading-relaxed">{renderInline(item.join(' '), `ul${idx}-${ii}`)}</span>
                  </li>
                ))}
              </ul>
            );
          case 'ol': {
            const items = groupListItems(b.lines, /^\d+[.)]\s+/);
            return (
              <ol key={idx} className="my-3 space-y-2">
                {items.map((item, ii) => {
                  const joined = item.join(' ');
                  const { border, bg, label } = severityStyle(joined);
                  return (
                    <li
                      key={ii}
                      className={`flex gap-3 rounded-lg border-l-[3px] ${border} ${bg} px-3 py-2.5`}
                    >
                      <span className={`font-mono text-xs font-bold mt-0.5 select-none flex-shrink-0 ${label} opacity-70`}>{ii + 1}.</span>
                      <span className={`min-w-0 ${label}`}>{renderInline(joined, `ol${idx}-${ii}`)}</span>
                    </li>
                  );
                })}
              </ol>
            );
          }
          default:
            return (
              <p key={idx} className="my-2 first:mt-0 text-gray-200 leading-relaxed">
                {renderInline(b.lines.join(' '), `p${idx}`)}
              </p>
            );
        }
      })}
    </div>
  );
};

export default Markdown;

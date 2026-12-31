// Range represents a range of offsets.
export type Range = { start: number; end: number };

// parse extracts pairs of guillemets from text. It returns the ranges in the order of their closing
// guillemets, and the text without guillemets.
export function parse(text: string): { ranges: Range[]; source: string } {
  const ranges: Range[] = [];
  const stack: number[] = [];
  let source = '';
  for (const c of text) {
    if (c === '«') {
      stack.push(source.length);
    } else if (c === '»') {
      const start = stack.pop();
      if (start === undefined) {
        throw new Error('unexpected closing guillemet in ' + text);
      }
      ranges.push({ start, end: source.length });
    } else {
      source += c;
    }
  }
  if (stack.length > 0) {
    throw new Error('missing closing guillemet in ' + text);
  }
  return { ranges, source };
}

// create returns the text with guillemets inserted at the given (non-empty) ranges.
export function create(text: string, ranges: Range[]): string {
  let ret = '';
  for (let i = 0; i <= text.length; i++) {
    ret += '»'.repeat(ranges.filter((r) => r.end === i).length);
    ret += '«'.repeat(ranges.filter((r) => r.start === i).length);
    ret += text.substring(i, i + 1);
  }
  return ret;
}

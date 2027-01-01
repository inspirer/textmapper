import * as markup from '../markup/markup';
import { Lexer } from './lexer';
import { NodeType } from './listener';
import { Parser } from './parser';

function parse(source: string, listener: (t: NodeType, start: number, end: number) => void) {
  return new Parser(listener).parse(new Lexer(source));
}

// Inputs mark all nodes of the tested type with guillemets.
const tests: [NodeType, string[]][] = [
  [NodeType.Arrow, [
    '«() => a»',
    '(«(a) => b»), (c)',
    '«(a, b = «(c) => d») => «(e) => f»»',
    '«(a = «(b = «(c = d) => e») => f») => g»',
    '(«(a = (b), c = «() => (d)») => e»)',
  ]],
  [NodeType.Paren, [
    '«(a)», () => «(b)»',
    '«(«(«(a)»)»)»',
    '(a = «(b)», c = () => «(d)») => «(e)»',
    '«((a = «(b)») => «(c)»)»',
  ]],
  [NodeType.Param, [
    '(«a», «b = (c)») => d',
    '(«a = («b = («c») => d») => e», «f») => (g)',
  ]],
];

describe('Arrow Parser', () => {
  for (const [type, inputs] of tests) {
    test('should report ' + NodeType[type], () => {
      for (const input of inputs) {
        const { source } = markup.parse(input);
        const got: markup.Range[] = [];
        const res = parse(source, (t, start, end) => {
          if (t === type) {
            got.push({ start, end });
          }
        });
        expect(res).toEqual({});
        expect(markup.create(source, got)).toBe(input);
      }
    });
  }

  test('should report syntax errors', () => {
    for (const [input, offset] of [
      ['(a, b)', 2],
      ['()', 1],
      ['(a = (b, c) => d)', 3],
      ['((a) => b', 9],
      ['(a = (b, c)) => d', 3],
      ['(a) =>', 6],
    ] as [string, number][]) {
      expect(parse(input, () => {}).err?.offset).toBe(offset);
    }
  });

  test('should evaluate nested lookaheads in linear time', () => {
    // Without a cache for the results, every level doubles the time.
    const nested = '(a = '.repeat(500) + 'b' + ') => c'.repeat(500);
    // The cache does not keep all of these results.
    const text = nested + ', (a = (b)) => (c)'.repeat(5000);

    const count = new Map<NodeType, number>();
    const res = parse(text, (t) => {
      count.set(t, (count.get(t) ?? 0) + 1);
    });
    expect(res).toEqual({});
    expect(count.get(NodeType.Arrow)).toBe(5500);
    expect(count.get(NodeType.Paren)).toBe(10000);
  });
});

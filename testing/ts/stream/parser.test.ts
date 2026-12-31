import * as markup from '../markup/markup';
import { NodeType } from './listener';
import { ErrorHandler, Parser, StopOnFirstError, SyntaxError } from './parser';
import { TokenStream } from './stream';

type Node = { type: NodeType; start: number; end: number };

// parse returns the nodes in the order in which the parser reported them.
function parse(source: string, eh: ErrorHandler = () => true): { nodes: Node[]; err?: SyntaxError } {
  const nodes: Node[] = [];
  const listener = (type: NodeType, start: number, end: number) => {
    nodes.push({ type, start, end });
  };
  const res = new Parser(eh, listener).parseFile(new TokenStream(source, listener));
  return { nodes, err: res.err };
}

// Inputs mark all nodes of the tested type with guillemets.
const tests: [NodeType, string[]][] = [
  [NodeType.Stmt, [
    '«a = 1;» «b = [];»',
    '«a = 1;» b 2; «c = 3;»',
  ]],
  [NodeType.List, [
    'a = «[1, «[2]», «[]»]»;',
  ]],
  [NodeType.Num, [
    'a = «1»; b = [«2», «34»];',
  ]],
  [NodeType.Target, [
    '«a» = 1; b; «c», «d» = 2;',
  ]],
  [NodeType.Ref, [
    '«a»; b = 1; «c», «d»;',
  ]],
  [NodeType.Comment, [
    '«# one»\na = 1; «# two»\n«# three»\nb = [2, «# four»\n3]; «# five»',
    'a «# one»\n 1 «# two»\n 2; «# three»',
    // The parser sees these comments twice because of the lookahead.
    'a, «# one»\nb = 1; c, «# two»\nd;',
  ]],
  [NodeType.Id, [
    '«a» = 1; «b» = [2];',
    // These tokens are skipped.
    '«a» «b» [«c»; «d» = 1;',
  ]],
  [NodeType.InvalidToken, [
    'a «$» = «%» 1;',
    'a «$» 1 «%»; b = 2;',
  ]],
  [NodeType.Problem, [
    'a = 1; «b 2;» c = 3; «= ;»',
    '«a = 1, 2;» b = 3;',
    // Errors inside brackets do not affect what is around them.
    'a = [«1 2; b = 3»]; c = [1, [«= ;», 2]];',
    'a = 1; «$ 2;»',
  ]],
];

describe('Stream Parser', () => {
  for (const [type, inputs] of tests) {
    test('should report ' + NodeType[type], () => {
      for (const input of inputs) {
        const { source } = markup.parse(input);
        const { nodes, err } = parse(source);
        expect(err).toBeUndefined();
        expect(markup.create(source, nodes.filter((n) => n.type === type))).toBe(input);
      }
    });
  }

  test('should report comments before the next token', () => {
    const { nodes } = parse('# one\na = # two\n1;');
    expect(nodes.map((n) => NodeType[n.type])).toEqual(
      ['Comment', 'Id', 'Target', 'Comment', 'Num', 'Stmt', 'File']);
  });

  test('should return values', () => {
    const parser = new Parser(StopOnFirstError, () => {});
    const stream = (text: string) => new TokenStream(text, () => {});
    expect(parser.parseName(stream(' # comment\n abc '))).toEqual({ res: 'abc' });
    expect(parser.parseName(stream('abc 1'))).toEqual({ err: { offset: 4, endoffset: 5 } });
    // This input does not have to end after the number.
    expect(parser.parseNum(stream('42 abc'))).toEqual({ res: 42 });
    expect(parser.parseNum(stream('abc'))).toEqual({ err: { offset: 0, endoffset: 3 } });
    expect(parser.parseFile(stream('a = 1;'))).toEqual({});
  });

  test('should stop when the error handler returns false', () => {
    const { nodes, err } = parse('a = 1; # one\nb 2;', StopOnFirstError);
    expect(err).toEqual({ offset: 15, endoffset: 16 });
    expect(nodes.map((n) => NodeType[n.type])).toEqual(
      ['Id', 'Target', 'Num', 'Stmt', 'Comment', 'Id', 'Ref']);
  });
});

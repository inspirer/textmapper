import * as markup from '../markup/markup';
import { Lexer } from './lexer';
import { NodeType } from './listener';
import { Parser, SyntaxError } from './parser';

// Inputs mark all nodes of the tested type with guillemets.
const tests: [NodeType, string[]][] = [
  [NodeType.EmptyObject, [
    '«{}»',
    '«{ /* comment */ }»',
    '{"aa": «{}» }',
  ]],
  [NodeType.JSONObject, [
    '«{ "a" : "b" }»',
    '«{ "a" : ["b"] }»',
    '«{ "a" : {} }»',
    '«{ "a" : «{"q":true}» }»',
  ]],
  [NodeType.JSONArray, [
    '{ "a" : «["b"]» }',
    ' «[]» ',
  ]],
  [NodeType.JSONText, [
    '«{ "a" : ["b", null] }»',
    ' «"aa"» ',
  ]],
  [NodeType.JSONMember, [
    '[{ «"a" : ["b"]», «"q":[]» }]',
  ]],
  [NodeType.JSONValue, [
    '«{ "a" : «[«"b"»]» }»',
    ' «"aa"» ',
  ]],
  [NodeType.MultiLineComment, [
    '{ "a"«/* abc */» : [] }',
  ]],
  [NodeType.JSONString, [
    '{ «"a"» : [«"b"»] }',
  ]],
  [NodeType.InvalidToken, [
    '{ "a" : [«%» 1, 2] }',
  ]],
  [NodeType.SyntaxProblem, [
    '{ «"a" "b"» }',
    '{ «"a": 1 2», "b": 3, «"c" 4» }',
    '[«1 2», 3, «:»]',
    '{ "a": { «"b" 1» }, "c": 2, "d": [«3 4»] }',
    // Errors inside brackets do not affect what is around them.
    '[{ «"a" 1 ]», «2» }, 3]',
    '{ "a": [«1 2 }», 3], "b": [{ «4 ] :», "c": 5 }] }',
  ]],
];

describe('JSON Parser', () => {
  for (const [type, inputs] of tests) {
    test('should report ' + NodeType[type], () => {
      for (const input of inputs) {
        const { source } = markup.parse(input);
        const got: markup.Range[] = [];
        const parser = new Parser(
          () => true,
          (t, start, end) => {
            if (t === type) {
              got.push({ start, end });
            }
          },
        );
        expect(parser.parse(new Lexer(source))).toEqual({});
        expect(markup.create(source, got)).toBe(input);
      }
    });
  }

  test('should stop when the error handler returns false', () => {
    const errors: SyntaxError[] = [];
    const parser = new Parser(
      (err) => {
        errors.push(err);
        return errors.length < 2;
      },
      () => {},
    );
    const res = parser.parse(new Lexer('{ "a" "b",\n"c": 1, "d" 2, "e" 3 }'));
    expect(errors).toEqual([
      { line: 1, offset: 6, endoffset: 9 },
      { line: 2, offset: 23, endoffset: 24 },
    ]);
    expect(res.err).toEqual(errors[1]);
  });
});

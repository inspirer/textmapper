# A JSON grammar in the style of a Bison grammar: semantic actions build the value of the input,
# while the parser also reports nodes to a listener. It follows testing/cpp/json/json.tm and
# exercises the features of the Rust templates that large Bison-style grammars depend on: typed
# symbols, parse parameters, mid-rule actions, optional symbols and lists, lookaheads, error
# recovery and errors returned by semantic actions.

language json(rust);

tokenLineOffset = true
tokenColumn = true
optimizeTables = true
eventBased = true
extraTypes = ["NonExistingType"]
parseParams = ["options: &'o Options", "warnings: &'w mut Vec<Warning>"]
scanBytes = true

:: lexer

%s initial, foo;

'{': /\{/
'}': /\}/
'[': /\[/
']': /\]/
':': /:/
',': /,/

<foo> Foo: /\#/

space: /[\t\r\n ]+/ (space)

commentChars = /([^*]|\*+[^*\/])*\**/
MultiLineComment: /\/\*{commentChars}\*\// (space)

hex = /[0-9a-fA-F]/

JSONString {&'a str}: /"([^"\\]|\\(["\/\\bfnrt]|u{hex}{4}))*"/

fraction = /\.[0-9]+/
exp = /[eE][+-]?[0-9]+/
JSONNumber {&'a str}: /-?(0|[1-9][0-9]*){fraction}?{exp}?/

id: /[a-zA-Z][a-zA-Z0-9]*/ (class)

kw_null: /null/
'true': /true/
'false': /false/

'A': /A/
'A': /α/
'B': /B/

'A': /A!/ { /* some code */ }

error:
invalid_token:

:: parser

%input JSONText;

%inject MultiLineComment -> MultiLineComment/Bar,Foo;
%inject invalid_token -> InvalidToken;
%inject JSONString -> JsonString;

%generate Literals = set(first JSONValue<+A>);

%flag A;

JSONText {Value<'a>} -> JSONText :
    JSONValue<+A>[val] { $$ = $val; } ;

JSONValue<A> {Value<'a>} -> JSONValue :
    kw_null      { $$ = Value::Null; }
  | 'true'       { $$ = Value::Bool(true); }
  | 'false'      { $$ = Value::Bool(false); }
  | [A] 'A'      { $$ = Value::Letter('A'); }
  | [!A] 'B'     { $$ = Value::Letter('B'); }
  | JSONObject
  | EmptyObject
  | JSONArray
  | JSONString
  | JSONNumber   { $$ = Value::Number(parse_number($JSONNumber, @JSONNumber)?); }
;

EmptyObject {Value<'a>} -> EmptyObject :
    (?= EmptyObject) '{' '}'   { @$.begin = @1.begin; $$ = Value::Object(Vec::new()); } ;

JSONObject {Value<'a>} -> JSONObject/Foo :
    (?= !EmptyObject) '{' JSONMemberList? '}'
      {
        @$.begin = @1.begin;
        let members = $JSONMemberList.unwrap_or_default();
        self.check_duplicates(&members)?;
        $$ = Value::Object(members);
      }
;

JSONMember {Member<'a>} -> JSONMember/Foo :
    JSONString ':'[b] { self.check_key($JSONString, @JSONString)?; } JSONValue<~A>
      {
        $$ = Member {
            key: $JSONString,
            key_location: @JSONString,
            value: $JSONValue,
        };
      }
  | error -> SyntaxProblem
;

JSONMemberList {Vec<Member<'a>>} :
    JSONMember                                 { $$ = vec![$JSONMember]; }
  | JSONMemberList .foo ',' JSONMember         { $$ = $JSONMemberList; $$.push($JSONMember); }
;

JSONArray {Value<'a>} -> JSONArray/Foo :
    .bar '[' JSONElementListopt ']'   { $$ = Value::Array($JSONElementListopt.unwrap_or_default()); } ;

JSONElementList {Vec<Value<'a>>} :
    (JSONValue<+A> separator ',')+ ;

%%

{{ define "parseError" -}}
/// The error type of the parser and of its semantic actions.
pub type Error = crate::Error;

{{ end -}}

{{ define "parserUses" -}}
use super::lexer::{Lexer, Location};
use super::listener::*;
use super::token::{NUM_TOKENS, Token};
use crate::{Member, Options, Value, Warning, parse_number};
{{ end -}}

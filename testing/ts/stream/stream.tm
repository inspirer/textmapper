# Settings such as "size = [1, 2];", for features that the other TypeScript parsers do not use: a
# token stream that reports comments and other tokens, and inputs that return values.
#
# There are no semantic actions in TypeScript. A nonterminal gets the value of its first symbol.

language stream(ts);

eventBased = true
tokenStream = true

:: lexer

whitespace: /[ \t\r\n]+/ (space)
comment: /#[^\n]*/ (space)

id {string}: /[a-z]+/ { this._value = this.text(); }
num {number}: /[0-9]+/ { this._value = Number(this.text()); }

'=': /=/
',': /,/
';': /;/
'[': /\[/
']': /\]/

error:
invalid_token:

:: parser

%input File, Name, Num no-eoi;

%inject comment -> Comment;
%inject invalid_token -> InvalidToken;
%inject id -> Id;

File -> File :
    Stmt* ;

Stmt -> Stmt :
    Name '=' Value ';'
  | error ';' -> Problem
;

Name {string} :
    id ;

Value :
    Num
  | List
;

Num {number} -> Num :
    num ;

List -> List :
    '[' (Value separator ',')* ']' ;

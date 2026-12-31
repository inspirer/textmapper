# Settings such as "size = [1, 2];", for features that the other TypeScript parsers do not use: a
# token stream that reports comments and other tokens, inputs that return values, and a parser that
# does not track lines.
#
# There are no semantic actions in TypeScript. A nonterminal gets the value of its first symbol.

language stream(ts);

eventBased = true
tokenStream = true
tokenLine = false
recursiveLookaheads = true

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

# Only the '=' after the names tells whether they get a new value.
Stmt -> Stmt :
    (?= StartOfAssignment) (Target separator ',')+ '=' Value ';'
  | (?= !StartOfAssignment) (Ref separator ',')+ ';'
  | error ';' -> Problem
;

Target -> Target :
    Name ;

Ref -> Ref :
    Name ;

StartOfAssignment :
    (id separator ',')+ '=' ;

Name {string} :
    id ;

Value :
    Num
  | List
;

Num {number} -> Num :
    num ;

List -> List :
    '[' .recoveryScope (Item separator ',')* ']' ;

Item :
    Value
  | error -> Problem
;

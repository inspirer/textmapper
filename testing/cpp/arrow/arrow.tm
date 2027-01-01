# A grammar with lookaheads that need other lookaheads.
#
# An opening parenthesis starts a parenthesized expression or the parameters of a function, and only
# the arrow after the closing one tells which. The default values of parameters are expressions too,
# so while the parser looks for this arrow, it has to answer the same question over and over again.

language arrow(cc);

namespace = "arrow"
includeGuardPrefix = "EXAMPLES_ARROW_"
filenamePrefix = "arrow_"
optimizeTables = true
eventBased = true
recursiveLookaheads = true

:: lexer

whitespace: /[ \t\r\n]+/ (space)
id: /[a-zA-Z_][a-zA-Z_0-9]*/

'(': /\(/
')': /\)/
',': /,/
'=': /=/
'=>': /=>/

invalid_token:

:: parser

%input File;

File -> File :
    Exprs ;

Exprs :
    Expr
  | Exprs ',' Expr
;

Expr :
    Name
  | Arrow
  | Paren
;

Name -> Name :
    id ;

Arrow -> Arrow :
    (?= StartOfArrow) '(' Params? ')' '=>' Expr { @$.begin = @1.begin; } ;

Paren -> Paren :
    (?= !StartOfArrow) '(' Expr ')' { @$.begin = @1.begin; } ;

Params :
    Param
  | Params ',' Param
;

Param -> Param :
    id
  | id '=' Expr
;

StartOfArrow :
    '(' Params? ')' '=>' ;

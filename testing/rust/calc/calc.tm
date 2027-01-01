# A calculator in the style of the classic Bison examples: precedence declarations resolve the
# ambiguities of the expression grammar, and semantic actions build a syntax tree that the
# library evaluates. It covers the parts of the Rust templates that the other test grammars do
# not: LALR tables without optimization, a token stream that reports comments, several inputs
# (one of them without the end of input), error recovery in a grammar with values, and
# recursiveLookaheads with a token stream (assignments have a lookahead only for this reason,
# LALR(1) does not need it).
#
# Parsing an input without the end of input stops as soon as the input nonterminal is reduced,
# so such an input needs an explicit end, like the semicolon of a statement.

language calc(rust);

eventBased = true
tokenStream = true
recursiveLookaheads = true

:: lexer

WhiteSpace: /[ \t\r\n]+/ (space)
Comment: /#[^\n]*/ (space)

Number {f64}: /[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?/
Name {&'a str}: /[a-zA-Z_][a-zA-Z_0-9]*/ (class)

'let': /let/

'+': /\+/
'-': /-/
'*': /\*/
'/': /\//
'^': /\^/
'(': /\(/
')': /\)/
'=': /=/
',': /,/
';': /;/

# A pseudo-token for the precedence of unary minus.
UMINUS:

error:
invalid_token:

:: parser

%input Program, Expr, Stmt no-eoi;

%inject Comment -> Comment;
%inject invalid_token -> InvalidToken;

%left '+' '-';
%left '*' '/';
%right '^';
%nonassoc UMINUS;

Program {Vec<Stmt<'a>>} -> Program :
    Stmt*
;

Stmt {Stmt<'a>} -> Stmt :
    (?= !StartOfAssignment) Expr ';'
                                 { $$ = Stmt::Expr($Expr); }
  | (?= StartOfAssignment) Name '=' Expr ';'
                                 { $$ = Stmt::Assign($Name, $Expr); }
  | 'let' Name '=' Expr ';'      { $$ = Stmt::Let($Name, $Expr); }
  | error ';'                    { $$ = Stmt::Error(@error); }
;

StartOfAssignment :
    Name '=' ;

Expr {Expr<'a>} -> Expr :
    Expr '+' Expr                { $$ = Expr::binary('+', $1, $3); }
  | Expr '-' Expr                { $$ = Expr::binary('-', $1, $3); }
  | Expr '*' Expr                { $$ = Expr::binary('*', $1, $3); }
  | Expr '/' Expr                { $$ = Expr::binary('/', $1, $3); }
  | Expr '^' Expr                { $$ = Expr::binary('^', $1, $3); }
  | '-' Expr %prec UMINUS        { $$ = Expr::Neg(Box::new($2)); }
  | '(' Expr ')'                 { $$ = $2; }
  | Number                       { $$ = Expr::Number($Number); }
  | Name                         { $$ = Expr::Var($Name); }
  | Name '(' (Expr separator ',')*[args] ')'
                                 { $$ = Expr::Call($Name, $args); }
;

%%

{{ define "parserUses" -}}
use super::lexer::Location;
use super::listener::*;
use super::stream::TokenStream;
use super::token::{NUM_TOKENS, Token};
use crate::{Expr, Stmt};
{{ end -}}

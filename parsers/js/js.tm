# ECMAScript 2016 Language Grammar (Standard ECMA-262, 7th Edition / June 2016)
# This grammar also covers:
#   JSX - a popular language extension for React.
#   TypeScript 2.8 (see typescriptlang.org)
language js(go);

lang = "js"
package = "github.com/inspirer/textmapper/parsers/js"
nonBacktracking = true
eventBased = true
eventFields = true
eventAST = true
writeBison = true
fileNode = "File"
cancellable = true
cancellableFetch = true
recursiveLookaheads = true
optimizeTables = true
extraTypes = ["InsertedSemicolon"]
customImpl = ["fetchNext", "Parser", "ParserInit", "parse", "recoverFromError", "session", "skipBrokenCode", "lexerCopy", "streamNext", "streamLine"]
tokenStream = true

:: lexer

%s initial, div, template, templateDiv, templateExpr, templateExprDiv, jsxTypeArgs;
%x jsxTag, jsxClosingTag, jsxText;

# Accept end-of-input in all states.
<*> eoi: /{eoi}/

invalid_token:
error:

<initial, div, template, templateDiv, templateExpr, templateExprDiv, jsxTag, jsxTypeArgs, jsxClosingTag> {
  WhiteSpace: /[\t\x0b\x0c\x20\xa0\ufeff\p{Zs}]/ (space)

  # LineTerminatorSequence
  WhiteSpace: /[\n\r\u2028\u2029]|\r\n/ (space)

  commentChars = /([^*]|\*+[^*\/])*\**/
  MultiLineComment:  /\/\*{commentChars}\*\//     (space)
  # Note: the following rule disables backtracking for incomplete multiline comments, which
  # would otherwise be reported as '/', '*', etc.
  invalid_token: /\/\*{commentChars}/
  SingleLineComment: /\/\/[^\n\r\u2028\u2029]*/   (space)
}

# Shebang.
SingleLineComment: /#![^\n\r\u2028\u2029]*/   (space)

# Note: see http://unicode.org/reports/tr31/
# ID_Start and ID_Continue include the few Other_ID_Start and Other_ID_Continue characters, and
# exclude Pattern_Syntax, which only U+2E2F VERTICAL TILDE of the letters belongs to.
IDStart = /\p{Lu}|\p{Ll}|\p{Lt}|[\p{Lm}-[\u2e2f]]|\p{Lo}|\p{Nl}|[\u1885\u1886\u2118\u212e\u309b\u309c]/
IDContinue = /{IDStart}|\p{Mn}|\p{Mc}|\p{Nd}|\p{Pc}|[\u00b7\u0387\u1369-\u1371\u19da\u30fb\uff65]/
JoinControl = /\u200c|\u200d/

hex = /[0-9a-fA-F]/
unicodeEscapeSequence = /u(\{{hex}+\}|{hex}{4})/
brokenEscapeSequence = /\\(u({hex}{0,3}|\{{hex}*))?/

identifierStart = /{IDStart}|$|_|\\{unicodeEscapeSequence}/
identifierPart =  /{identifierStart}|{IDContinue}|{JoinControl}/

Identifier: /{identifierStart}{identifierPart}*/    (class)
PrivateIdentifier: /#{identifierStart}{identifierPart}*/
# Note: the following rule disables backtracking for incomplete identifiers.
invalid_token: /#?({identifierStart}{identifierPart}*)?{brokenEscapeSequence}/

# Keywords.
'await':      /await/
'break':      /break/
'case':       /case/
'catch':      /catch/
'class':      /class/
'const':      /const/
'continue':   /continue/
'debugger':   /debugger/
'default':    /default/
'delete':     /delete/
'do':         /do/
'else':       /else/
'export':     /export/
'extends':    /extends/
'finally':    /finally/
'for':        /for/
'function':   /function/
'if':         /if/
'import':     /import/
'in':         /in/
'instanceof': /instanceof/
'new':        /new/
'return':     /return/
'super':      /super/
'switch':     /switch/
'this':       /this/
'throw':      /throw/
'try':        /try/
'typeof':     /typeof/
'var':        /var/
'void':       /void/
'while':      /while/
'with':       /with/
'yield':      /yield/

# Future-reserved.
'enum':  /enum/

# Literals.
'null':  /null/
'true':  /true/
'false': /false/

# Soft (contextual) keywords.
'as':      /as/
'assert':  /assert/
'asserts': /asserts/
'async':   /async/
'from':    /from/
'get':     /get/
'let':     /let/
'of':      /of/
'set':     /set/
'static':  /static/
'target':  /target/
'satisfies': /satisfies/
'out': /out/

# Strict mode keywords:
#   implements interface package private protected public

# Typescript. A.0 Keywords

# The following keywords cannot be used as identifiers in strict mode code, but
# are otherwise not restricted:
'implements':   /implements/
'interface':    /interface/
'private':      /private/
'protected':    /protected/
'public':       /public/

# The following keywords cannot be used as user defined type names, but are
# otherwise not restricted:
'any':     /any/
'unknown': /unknown/
'boolean': /boolean/
'number':  /number/
'string':  /string/
'symbol':  /symbol/
'bigint': /bigint/
'undefined': /undefined/
'never': /never/
'object': /object/

# The following keywords have special meaning in certain contexts, but are
# valid identifiers:
'abstract':    /abstract/
'constructor': /constructor/
'declare':     /declare/
'global':      /global/
'is':          /is/
'module':      /module/
'namespace':   /namespace/
'override':    /override/
'require':     /require/
'type':        /type/
'accessor':    /accessor/

# ES2026+ soft keywords.
'using':  /using/
'defer':  /defer/
'source': /source/

# Typescript 2.0+
'readonly': /readonly/
'keyof': /keyof/
'unique': /unique/
'infer': /infer/

# End of typescript keywords.

# Punctuation
'{': /\{/
'}':          /* See below */
'(': /\(/
')': /\)/
'[': /\[/
']': /\]/
'.': /\./
invalid_token: /\.\./
'...': /\.\.\./
';': /;/
',': /,/
'<': /</
'>': />/
'<=': /<=/
'>=': />=/
'==': /==/
'!=': /!=/
'===': /===/
'!==': /!==/
'@': /@/
'+': /\+/
'-': /-/
'*': /\*/
'/':          /* See below */
'%': /%/
'++': /\+\+/
'--': /--/
'<<': /<</
'>>': />>/
'>>>': />>>/
'&': /&/
'|': /\|/
'^': /^/
'!': /!/
'~': /~/
'&&': /&&/
'||': /\|\|/
'?': /\?/
'??': /\?\?/
invalid_token: /\?\.[0-9]/   { l.rewind(l.tokenOffset+1); tok = token.QUEST }
'?.': /\?\./
':': /:/
'=': /=/
'+=': /\+=/
'-=': /-=/
'*=': /\*=/
'/=':         /* See below */
'%=': /%=/
'<<=': /<<=/
'>>=': />>=/
'>>>=': />>>=/
'&=': /&=/
'|=': /\|=/
'^=': /^=/
'=>': /=>/
'**': /\*\*/
'**=': /\*\*=/
'??=': /\?\?=/
'||=': /\|\|=/
'&&=': /&&=/

# Separators are single underscores between digits. Non-strict code also has legacy octal (055 ==
# 45) and non-octal decimal (089, 08.5) literals, which have no separators and no BigInt form;
# 00.5 is two literals.

digits = /[0-9](_?[0-9])*/
decInt = /0|[1-9](_?[0-9])*|0[0-7]*[89][0-9]*/
oct = /[0-7]/
NumericLiteral: /{decInt}(\.{digits}?)?([eE][+-]?{digits})?/
NumericLiteral: /\.{digits}([eE][+-]?{digits})?/
NumericLiteral: /(0|[1-9](_?[0-9])*)n/
NumericLiteral: /0[xX]{hex}(_?{hex})*n?/
NumericLiteral: /0[oO]{oct}(_?{oct})*n?/
NumericLiteral: /0[bB][01](_?[01])*n?/
NumericLiteral: /0{oct}+/

# Malformed numbers form single invalid tokens.
int = /(0|0+([1-7](_*{oct})*_*)?[89](_*[0-9])*|[1-9](_*[0-9])*)/
frac = /\.([0-9](_*[0-9])*)?/
exp = /[eE][+-]?[0-9](_*[0-9])*/
bad_exp = /[eE][+-]?([0-9](_*[0-9])*_+)?/

invalid_token: /0[xXbBoO]/
invalid_token: /0[xX]{hex}(_*{hex})*_+/
invalid_token: /0[oO]{oct}(_*{oct})*_+([89a-fA-F][0-9a-fA-F_]*)?/
invalid_token: /0[bB][01](_*[01])*_+([2-9a-fA-F][0-9a-fA-F_]*)?/
invalid_token: /{int}{frac}?({bad_exp}|_+)|0+_+[0-9a-fA-F_]*|{int}_+{frac}_*({exp}|{bad_exp})?/
invalid_token: /\.[0-9](_*[0-9])*({bad_exp}|_+)/
invalid_token: /0+[1-7](_*{oct})*_+/
# Anything that looks like a number, but is not one, is invalid: consecutive separators, legacy
# octals with separators, and literals followed by an identifier character or a digit ("3in x",
# "08n", "1.toString()"). These rules lose to valid literals of the same length.
num = /{int}{frac}?{exp}?|0+[1-7](_*{oct})*|\.[0-9](_*[0-9])*{exp}?|0[xX]{hex}(_*{hex})*|0[oO]{oct}(_*{oct})*|0[bB][01](_*[01])*/
invalid_token: /{num}/  -1
invalid_token: /{num}{identifierPart}+/  -1
invalid_token: /{num}{identifierPart}*{brokenEscapeSequence}/  -1

# Legacy octal escapes (\1) and \8, \9 are allowed in non-strict code only, which is checked
# by a later pass.
escape = /\\([^xu\n\r\u2028\u2029]|x{hex}{2}|{unicodeEscapeSequence})/
lineCont = /\\([\n\r\u2028\u2029]|\r\n)/
# Strings may contain U+2028 and U+2029 (but no other line terminators).
dsChar = /[^\n\r"\\]|{escape}|{lineCont}/
ssChar = /[^\n\r'\\]|{escape}|{lineCont}/

StringLiteral: /"{dsChar}*"/
StringLiteral: /'{ssChar}*'/

# Tagged templates allow any escape sequence (their cooked value is undefined), so templates
# accept any character after a backslash.
tplEscape = /\\(.|\n)/
tplChars = /([^\$`\\]|\$*{tplEscape}|\$+[^\$\{`\\])*\$*/

<initial, div, templateExpr, templateExprDiv, jsxTypeArgs>
'}': /\}/

<initial, div, template, templateDiv, templateExpr, templateExprDiv, jsxTypeArgs> {
NoSubstitutionTemplate: /`{tplChars}`/
TemplateHead: /`{tplChars}\$\{/
}

<template, templateDiv> {
TemplateMiddle: /\}{tplChars}\$\{/
TemplateTail: /\}{tplChars}`/
}

<initial, template, templateExpr> {
reBS = /\\[^\n\r\u2028\u2029]/
reClass = /\[([^\n\r\u2028\u2029\]\\]|{reBS})*\]/
reFirst = /[^\n\r\u2028\u2029\*\[\\\/]|{reBS}|{reClass}/
reChar = /{reFirst}|\*/
reFlags = /(\$|_|{IDContinue}|{JoinControl})*/

RegularExpressionLiteral: /\/{reFirst}{reChar}*\/{reFlags}/
}

<div, templateDiv, templateExprDiv> {
'/': /\//
'/=': /\/=/
}

<jsxTag, jsxClosingTag> {
'<': /</
'>': />/
'/': /\//
'{': /\{/
':': /:/
'.': /\./
'=': /=/

jsxStringLiteral: /'[^']*'/
jsxStringLiteral: /"[^"]*"/

jsxIdentifier: /{identifierStart}({identifierPart}|-)*/
# Note: the following rule disables backtracking for incomplete identifiers.
invalid_token: /({identifierStart}({identifierPart}|-)*)?{brokenEscapeSequence}/
}

<jsxText> {
'{': /\{/
'<': /</

jsxText: /[^{}<>]+/
}

# For precedence resolution.
resolveShift:

# Inserted by the token stream after the arrow of a typed arrow function in StartOfArrowFunction
# and StartOfAsyncArrowFunction, when the arrow function must be followed by a colon.
checkColon:

:: parser

%input Module, Script, TypeSnippet, ExpressionSnippet, NamespaceNameSnippet;

%inject MultiLineComment -> MultiLineComment;
%inject SingleLineComment -> SingleLineComment;
%inject invalid_token -> InvalidToken;
%inject NoSubstitutionTemplate -> NoSubstitutionTemplate;
%inject TemplateHead -> TemplateHead;
%inject TemplateMiddle -> TemplateMiddle;
%inject TemplateTail -> TemplateTail;

TypeSnippet:
    Type ;

ExpressionSnippet:
    Expression<+In, ~Yield, ~Await> ;

NamespaceNameSnippet -> TsNamespaceName:
    NamespaceName ;

%assert empty set(follow error & ~('}' | ')' | ',' | ';' | ']'));

%generate beforeSemi = set(precede ';');
%generate beforeMemberExpr = set(precede MemberExpression<+Await, +Yield>);

%flag In;
%flag Yield;
%flag Await;
%flag NoAsync = false;

%flag WithoutNew = false;
%flag WithoutAsserts = false;
%flag WithoutKeywords = false;
%flag WithoutPredefinedTypes = false;
%flag WithoutImplements = false;
%flag WithoutFrom = false;
%flag WithoutSource = false;
%flag WithoutAs = false;
%flag WithoutSatisfies = false;
%flag WithoutType = false;
%flag WithoutOf = false;

# Function and class declarations can omit their names only after "export default".
%flag Default = false;

%lookahead flag NoLet = false;
%lookahead flag NoObjLiteral = false;
%lookahead flag NoFuncClass = false;
%lookahead flag NoAs = false;
%lookahead flag NoSatisfies = false;
%lookahead flag StartWithLet = false;

SyntaxError -> SyntaxProblem:
    error ;

IdentifierName<WithoutNew, WithoutAsserts, WithoutKeywords, WithoutFrom, WithoutAs, WithoutSatisfies, WithoutType, WithoutOf>:
    Identifier

# Keywords
  | [!WithoutNew] 'new'
  | [!WithoutAsserts] 'asserts'
  | [!WithoutKeywords] ('break' | 'do' | 'in' | 'typeof'
    | 'case' | 'else' | 'instanceof' | 'var'
    | 'catch' | 'export' | 'void'
    | 'class' | 'extends' | 'return' | 'while'
    | 'const' | 'finally' | 'super' | 'with'
    | 'continue' | 'for' | 'switch'
    | 'debugger' | 'function' | 'this'
    | 'default' | 'if' | 'throw'
    | 'delete' | 'import' | 'try'

    # Future-reserved.
    | 'enum'

    # NullLiteral | BooleanLiteral
    | 'null' | 'true' | 'false')

  # Reserved or not, depending on the context.
  | 'yield'
  | 'await'

  # Soft keywords
  | [!WithoutAs] 'as'
  | [!WithoutFrom] 'from'
  | 'get'
  | 'let'
  | [!WithoutOf] 'of'
  | 'set'
  | 'static'
  | 'target'
  | 'async'
  | 'assert'
  | 'out'

  # Typescript.
  | 'implements'
  | 'interface'
  | 'private'
  | 'protected'
  | 'public'
  | 'any'
  | 'unknown'
  | 'boolean'
  | 'number'
  | 'string'
  | 'symbol'
  | 'bigint'
  | 'undefined'
  | 'never'
  | 'object'
  | 'abstract'
  | 'constructor'
  | 'declare'
  | 'is'
  | 'module'
  | 'namespace'
  | 'override'
  | 'require'
  | [!WithoutType] 'type'
  | 'global'
  | 'readonly'
  | 'keyof'
  | 'unique'
  | 'infer'
  | 'accessor'
  | [!WithoutSatisfies] 'satisfies'
  | 'using'
  | 'defer'
  | 'source'
;

IdentifierNameDecl<WithoutNew> -> NameIdent:
    IdentifierName ;

IdentifierNameRef<WithoutAsserts, WithoutType, WithoutKeywords, WithoutNew> -> ReferenceIdent:
    IdentifierName ;

ClassPrivateRef -> ReferenceIdent:
    PrivateIdentifier ;

# A.2 Expressions

IdentifierReference<Yield, Await, NoAsync, WithoutPredefinedTypes> -> ReferenceIdent:
    # V8 runtime functions start with a percent sign.
# See http://stackoverflow.com/questions/11202824/what-is-in-javascript
    Identifier
  | '%' Identifier
  | [!Yield] 'yield'
  | [!Await] 'await'
  | [!NoLet] 'let'
  | [!NoAsync] 'async' (?= !StartOfAsyncArrowFunction)

  # Soft keywords
  | 'as'
  | 'assert'
  | 'asserts'
  | 'from'
  | 'get'
  | 'of'
  | 'set'
  | 'static'
  | 'target'
  | 'out'

  # Typescript.
  | 'implements'
  | 'interface' %prec resolveShift  # export default interface as {}
  | 'private'
  | 'protected'
  | 'public'
  | 'satisfies'
  | [!WithoutPredefinedTypes] ('any' | 'unknown' | 'boolean' | 'number' | 'string' | 'symbol'
    | 'bigint' | 'undefined' | 'never' | 'object')
  | 'abstract'
  | 'constructor'
  | 'declare'
  | 'is'
  # A declaration wins in "type as = A" and "namespace as {}".
  | 'module' %prec resolveShift
  | 'namespace' %prec resolveShift
  | 'override'
  | 'require'
  | 'type' %prec resolveShift
  | 'global'
  | 'accessor'
  | [!WithoutPredefinedTypes] ('keyof' | 'unique' | 'readonly' | 'infer')
  | 'using' (?= !StartOfUsingBinding)
  | 'defer'
  | 'source'
;

BindingIdentifier<WithoutImplements, WithoutAs, WithoutSatisfies, WithoutOf, WithoutFrom, WithoutSource> -> NameIdent:
    Identifier

  # These are allowed or not, depending on the context.
  | 'yield'
  | 'await'

  # Soft keywords
  | [!WithoutAs] 'as'
  | 'assert'
  | 'asserts'
  | [!WithoutFrom] 'from'
  | 'get'
  | 'let'
  | [!WithoutOf] 'of'
  | 'set'
  | 'static'
  | 'target'
  | 'async'
  | 'out'

  # Typescript.
  | [!WithoutImplements] 'implements'
  | 'interface'
  | 'private'
  | 'protected'
  | 'public'
  | 'any'
  | 'unknown'
  | 'boolean'
  | 'number'
  | 'string'
  | 'symbol'
  | 'bigint'
  | 'undefined'
  | 'never'
  | 'object'
  | 'abstract'
  | 'constructor'
  | 'declare'
  | 'is'
  | 'module'
  | 'namespace'
  | 'override'
  | 'require'
  | 'type'
  | 'global'
  | 'readonly'
  | 'keyof'
  | 'unique'
  | 'infer'
  | [!WithoutSatisfies] 'satisfies'
  | 'accessor'
  | 'using'
  | 'defer'
  | [!WithoutSource] 'source'
;

LabelIdentifier -> LabelIdent:
    Identifier

  # These are allowed or not, depending on the context.
  | 'yield'
  | 'await'

  # Soft keywords
  | 'as'
  | 'assert'
  | 'asserts'
  | 'from'
  | 'get'
  | 'let'
  | 'of'
  | 'set'
  | 'static'
  | 'target'
  | 'async'
  | 'out'

  # Typescript.
  | 'implements'
  | 'interface'
  | 'private'
  | 'protected'
  | 'public'
  | 'any'
  | 'unknown'
  | 'boolean'
  | 'number'
  | 'string'
  | 'symbol'
  | 'bigint'
  | 'undefined'
  | 'never'
  | 'object'
  | 'abstract'
  | 'constructor'
  | 'declare'
  | 'is'
  | 'module'
  | 'namespace'
  | 'override'
  | 'require'
  | 'type'
  | 'global'
  | 'readonly'
  | 'keyof'
  | 'unique'
  | 'infer'
  | 'satisfies'
  | 'accessor'
  | 'using'
  | 'defer'
  | 'source'
;

PrimaryExpression<Yield, Await, NoAsync> -> Expr /* interface */:
    ('this' -> This)     -> ThisExpr
  | IdentifierReference  -> IdentExpr
  | Literal
  | ArrayLiteral
  | [!NoObjLiteral] ObjectLiteral
  | [!NoFuncClass] FunctionExpression
  | [!NoFuncClass] ClassExpression
  | [!NoFuncClass] GeneratorExpression
  | [!NoFuncClass] AsyncFunctionExpression
  | [!NoFuncClass] AsyncGeneratorExpression
  | RegularExpressionLiteral -> Regexp
  | TemplateLiteral
  | (?= !StartOfArrowFunction) Parenthesized
  | (?= !StartOfArrowFunction) JSXElement
  | (?= !StartOfArrowFunction) JSXFragment
;

Parenthesized<Yield, Await> -> Parenthesized:
    '(' Expression<+In> ')'
  | '(' BrokenExpr ')'
;

Literal -> Literal:
    'null'
  | 'true'
  | 'false'
  | NumericLiteral
  | StringLiteral
;

ArrayLiteral<Yield, Await> -> ArrayLiteral:
    '[' Elisionopt ']'
  | '[' ElementList ']'
  | '[' ElementList ',' Elisionopt ']'
;

ElementList<Yield, Await>:
    Elisionopt list+=AssignmentExpression<+In>
  | Elisionopt list+=SpreadElement
  | ElementList ',' Elisionopt list+=AssignmentExpression<+In>
  | ElementList ',' Elisionopt list+=SpreadElement
;

Elision:
    list+=(',' -> NoElement as Expr)
  | Elision list+=(',' -> NoElement as Expr)
;

SpreadElement<Yield, Await> -> Expr /* interface */:
    '...' AssignmentExpression<+In> -> SpreadElement ;

ObjectLiteral<Yield, Await> -> ObjectLiteral:
    '{' '}'
  | '{' .recoveryScope PropertyDefinitionList '}'
  | '{' .recoveryScope PropertyDefinitionList ',' '}'
;

PropertyDefinitionList<Yield, Await>:
    PropertyDefinition
  | PropertyDefinitionList ',' PropertyDefinition
;

%interface PropertyName, PropertyDefinition;

# A shorthand property with an initializer is valid only in a pattern, as in "({a = 1} = b)";
# a later pass checks that.
PropertyDefinition<Yield, Await> -> PropertyDefinition /* interface */:
    (IdentifierReference -> NameIdent) Initializeropt<+In>       -> ShorthandProperty
  | Modifiers? PropertyName ':' value=AssignmentExpression<+In>  -> Property
  | Modifiers? MethodDefinition<+WithBody>                       -> ObjectMethod
  | SyntaxError
  | '...' AssignmentExpression<+In> -> SpreadProperty
;

PropertyName<Yield, Await, WithoutNew> -> PropertyName /* interface */:
    LiteralPropertyName
  | ComputedPropertyName
;

LiteralPropertyName<WithoutNew> -> LiteralPropertyName:
    IdentifierNameDecl
  | (PrivateIdentifier -> NameIdent)
  | (StringLiteral -> Literal)
  | (NumericLiteral -> Literal)
;

ComputedPropertyName<Yield, Await> -> ComputedPropertyName:
    '[' AssignmentExpression<+In> ']' ;

Initializer<In, Yield, Await> -> Initializer:
    '=' (AssignmentExpression | BrokenExpr) ;

TemplateLiteral<Yield, Await> -> TemplateLiteral:
    template+=NoSubstitutionTemplate
  | template+=TemplateHead substitution+=Expression<+In> TemplateSpans
;

TemplateSpans<Yield, Await>:
    template+=TemplateTail
  | TemplateMiddleList template+=TemplateTail
;

TemplateMiddleList<Yield, Await>:
    template+=TemplateMiddle substitution+=Expression<+In>
  | TemplateMiddleList template+=TemplateMiddle substitution+=Expression<+In>
;

TemplateLiteralType -> TsTemplateLiteralType:
    template+=NoSubstitutionTemplate
  | template+=TemplateHead substitution+=Type TemplateSpansType
;

TemplateSpansType:
    template+=TemplateTail
  | TemplateMiddleListType template+=TemplateTail
;

TemplateMiddleListType:
    template+=TemplateMiddle substitution+=Type
  | TemplateMiddleListType template+=TemplateMiddle substitution+=Type
;

MemberExpression<Yield, Await, NoAsync, flag NoLetOnly=false> -> Expr /* interface */:
    [!NoLetOnly && !StartWithLet] PrimaryExpression
  | [NoLetOnly && !StartWithLet] PrimaryExpression<+NoLet>
  | [StartWithLet && !NoLetOnly] ('let' -> ReferenceIdent)                                             -> IdentExpr
  | [StartWithLet] expr=MemberExpression<+NoLetOnly, ~NoAsync> '[' index=Expression<+In> ']'           -> IndexAccess
  | [!StartWithLet] expr=MemberExpression<~NoAsync, ~NoLetOnly> '[' index=Expression<+In> ']'           -> IndexAccess
  | [!StartWithLet] expr=((expr=MemberExpression<~NoAsync, ~NoLetOnly> (?= StartOfParametrizedCall) TypeArguments -> TsInstantiationExpr) -> Expr)
        '[' index=Expression<+In> ']' -> IndexAccess
  | expr=MemberExpression<~NoAsync, ~NoLetOnly> '.' selector=IdentifierNameRef                         -> PropertyAccess
  | expr=MemberExpression<~NoAsync, ~NoLetOnly> '.' selector=ClassPrivateRef                           -> PropertyAccess
  | tag=MemberExpression<~NoAsync, ~NoLetOnly> literal=TemplateLiteral                                 -> TaggedTemplate
  | tag=MemberExpression<~NoAsync, ~NoLetOnly> (?= StartOfParametrizedCall) TypeArguments literal=TemplateLiteral -> TaggedTemplate
  | expr=MemberExpression<~NoAsync, ~NoLetOnly> .noLineBreak '!'                                       -> TsNonNull
  | [!StartWithLet] SuperProperty
  | [!StartWithLet] MetaProperty
  | [!StartWithLet] 'new' expr=MemberExpression<~NoAsync, ~NoLetOnly> Arguments -> NewExpr
  | [!StartWithLet] 'new' expr=MemberExpression<~NoAsync, ~NoLetOnly> (?= StartOfParametrizedCall) TypeArguments %prec resolveShift -> NewExpr
;

SuperExpression -> Expr /* interface */:
    ('super' -> ReferenceIdent) -> SuperExpr ;

SuperProperty<Yield, Await> -> Expr /* interface */:
    expr=SuperExpression '[' index=Expression<+In> ']'   -> IndexAccess
  | expr=SuperExpression '.' selector=IdentifierNameRef  -> PropertyAccess
;

MetaProperty:
    NewTarget
  | ImportMeta
;

# import.meta, and import.defer or import.source before the arguments of a phase import.
ImportMeta -> ImportMeta:
    'import' '.' IdentifierNameRef ;

NewTarget -> NewTarget:
    'new' '.' 'target' ;

NewExpression<Yield, Await, NoAsync> -> Expr /* interface */:
    MemberExpression (?= !StartOfParametrizedCall)
  | [!StartWithLet] 'new' expr=NewExpression<~NoAsync> -> NewExpr
;

CallExpression<Yield, Await> -> Expr /* interface */:
    expr=MemberExpression Arguments                          -> CallExpr
  | expr=MemberExpression (?= StartOfParametrizedCall) TypeArguments %prec resolveShift  -> TsInstantiationExpr
  | [!StartWithLet] SuperCall                                -> CallExpr
  | [!StartWithLet] 'import' ImportArguments                 -> TsDynamicImport
  | expr=CallExpression Arguments                            -> CallExpr
  | expr=CallExpression (?= StartOfParametrizedCall) TypeArguments %prec resolveShift  -> TsInstantiationExpr
  | expr=CallExpression '[' index=Expression<+In> ']'        -> IndexAccess
  | expr=CallExpression '.' selector=IdentifierNameRef       -> PropertyAccess
  | expr=CallExpression '.' selector=ClassPrivateRef         -> PropertyAccess
  | expr=CallExpression .noLineBreak '!'                     -> TsNonNull
  | tag=CallExpression literal=TemplateLiteral               -> TaggedTemplate
  | tag=CallExpression (?= StartOfParametrizedCall) TypeArguments literal=TemplateLiteral -> TaggedTemplate
;

SuperCall<Yield, Await>:
    expr=SuperExpression Arguments ;

Arguments<Yield, Await> -> Arguments:
    (?= StartOfParametrizedCall) TypeArguments '(' (list=ArgumentList ','?)? ')'
  | '(' (list=ArgumentList ','?)? ')'
;

# Type arguments in expressions start a call, a tagged template or an instantiation expression
# when followed by '(', a template, or a token that cannot start an expression or is a binary
# operator other than '<', '>', '+' and '-'. Otherwise '<' is a comparison: "a < b > c".
StartOfParametrizedCall:
    ExpressionTypeArguments .afterTypeArguments ('(' | NoSubstitutionTemplate | TemplateHead | TemplateMiddle | TemplateTail | ')' | ']' | '}' | ','
        | ';' | ':' | '?' | '=' | '+=' | '-=' | '*=' | '/=' | '%=' | '**=' | '<<=' | '&=' | '^='
        | '|=' | '&&=' | '||=' | '??=' | '==' | '!=' | '===' | '!==' | '&&' | '||' | '??'
        | '&' | '|' | '^' | '*' | '/' | '%' | '**' | '<<' | '<=' | 'in' | 'instanceof' | 'as'
        | 'satisfies' | '?.' | eoi | 'const' | 'var' | 'if' | 'for' | 'while' | 'do' | 'switch'
        | 'try' | 'catch' | 'finally' | 'return' | 'break' | 'continue' | 'throw' | 'debugger'
        | 'with' | 'case' | 'default' | 'else' | 'export' | 'enum') ;

# Unlike in types, '>=' and '>>=' do not close type arguments in expressions: "a < b >= c" is a
# comparison (the token stream does not split them before .typeArgumentsEnd). The Javascript
# dialect has no type arguments in expressions: the token stream ends the input after
# .typeArgumentsStart.
ExpressionTypeArguments:
    '<' .typeArgumentsStart (Type separator ',')+ .typeArgumentsEnd '>' ;

# A module specifier and optional options.
ImportArguments<Yield, Await> -> Arguments:
    '(' list+=AssignmentExpression<+In> (',' list+=AssignmentExpression<+In>)? ','? ')' ;



ArgumentList<Yield, Await>:
    AssignmentExpression<+In>
  | SpreadElement
  | BrokenExpr
  | ArgumentList ',' AssignmentExpression<+In>
  | ArgumentList ',' SpreadElement
  | ArgumentList ',' BrokenExpr
;

BrokenExpr -> SyntaxProblem as Expr:
    error ;

OptionalLHS<Yield, Await>:
    MemberExpression
  | CallExpression
  | OptionalExpression
;

OptionalExpression<Yield, Await> -> Expr /* interface */:
    expr=OptionalLHS '?.' '[' index=Expression<+In> ']'     -> OptionalIndexAccess
  | expr=OptionalLHS '?.' selector=IdentifierNameRef        -> OptionalPropertyAccess
  | expr=OptionalLHS '?.' selector=ClassPrivateRef          -> OptionalPropertyAccess
  | expr=OptionalLHS '?.' Arguments                         -> OptionalCallExpr
  | tag=OptionalLHS '?.' literal=TemplateLiteral            -> OptionalTaggedTemplate
  | expr=OptionalExpression '[' index=Expression<+In> ']'   -> IndexAccess
  | expr=OptionalExpression '.' selector=IdentifierNameRef  -> PropertyAccess
  | expr=OptionalExpression '.' selector=ClassPrivateRef    -> PropertyAccess
  | expr=OptionalExpression Arguments                       -> CallExpr
  | expr=OptionalExpression (?= StartOfParametrizedCall) TypeArguments %prec resolveShift  -> TsInstantiationExpr
  | expr=OptionalExpression .noLineBreak '!'                -> TsNonNull
  | tag=OptionalExpression literal=TemplateLiteral          -> TaggedTemplate
  | tag=OptionalExpression (?= StartOfParametrizedCall) TypeArguments literal=TemplateLiteral -> TaggedTemplate
;

LeftHandSideExpression<Yield, Await, NoAsync> -> Expr /* interface */:
    NewExpression
  | CallExpression (?= !StartOfParametrizedCall)
  | OptionalExpression (?= !StartOfParametrizedCall)
;

UpdateExpression<Yield, Await> -> Expr /* interface */:
    LeftHandSideExpression
  | LeftHandSideExpression .noLineBreak '++'  -> PostInc
  | LeftHandSideExpression .noLineBreak '--'  -> PostDec
  | [!StartWithLet] '++' UnaryExpression      -> PreInc
  | [!StartWithLet] '--' UnaryExpression      -> PreDec
;

UnaryExpression<Yield, Await> -> Expr /* interface */:
    UpdateExpression
  | [!StartWithLet] 'delete' UnaryExpression  -> UnaryExpr
  | [!StartWithLet] 'void' UnaryExpression    -> UnaryExpr
  | [!StartWithLet] 'typeof' UnaryExpression  -> UnaryExpr
  | [!StartWithLet] '+' UnaryExpression       -> UnaryExpr
  | [!StartWithLet] '-' UnaryExpression       -> UnaryExpr
  | [!StartWithLet] '~' UnaryExpression       -> UnaryExpr
  | [!StartWithLet] '!' UnaryExpression       -> NotExpr
  | [!StartWithLet && Await] AwaitExpression
  | [!StartWithLet] (?= !StartOfArrowFunction) '<' Type '>' UnaryExpression -> TsCastExpr
  | [!StartWithLet] (?= !StartOfArrowFunction) '<' ('const' -> TsConst) '>' UnaryExpression -> TsCastConstExpr
;

%left resolveShift;
%left checkColon;

# Type arguments followed by '(', '[' or a template do not end a member expression, also after new:
# "new A<T>\n[0](1)" is "new (A<T>[0])(1)".
%nonassoc '(' '[' NoSubstitutionTemplate TemplateHead;

# Mixing ?? with || or && without parentheses is invalid; ?? binds like ||.
%left '||' '??';
%left '&&';
%left '|';
%left '^';
%left '&';
%left '==' '!=' '===' '!==';
%left '<' '>' '<=' '>=' 'instanceof' 'in' 'as' 'satisfies';
%left '<<' '>>' '>>>';
%left '-' '+';
%left '*' '/' '%';
%right '**';

BinaryExpression<In, Yield, Await> -> Expr /* interface */:
    UnaryExpression
  | left=BinaryExpression '+' right=BinaryExpression                      -> AdditiveExpr
  | left=BinaryExpression '-' right=BinaryExpression                      -> AdditiveExpr
  | left=BinaryExpression '<<' right=BinaryExpression                     -> ShiftExpr
  | left=BinaryExpression '>>' right=BinaryExpression                     -> ShiftExpr
  | left=BinaryExpression '>>>' right=BinaryExpression                    -> ShiftExpr
  | left=BinaryExpression '*' right=BinaryExpression                      -> MultiplicativeExpr
  | left=BinaryExpression '/' right=BinaryExpression                      -> MultiplicativeExpr
  | left=BinaryExpression '%' right=BinaryExpression                      -> MultiplicativeExpr
  | left=UpdateExpression '**' right=BinaryExpression                     -> ExponentiationExpr
  # TypeScript: "x as T ** 2" is "(x as T) ** 2".
  | [!NoAs] left=(left=BinaryExpression .noLineBreak 'as' Type<+NoQuest> -> TsAsExpr as Expr) '**' right=BinaryExpression  -> ExponentiationExpr
  | [!NoAs] left=(left=BinaryExpression .noLineBreak 'as' ('const' -> TsConst) -> TsAsConstExpr as Expr) '**' right=BinaryExpression  -> ExponentiationExpr
  | [!NoSatisfies] left=(left=BinaryExpression .noLineBreak 'satisfies' Type<+NoQuest> -> TsSatisfiesExpr as Expr) '**' right=BinaryExpression  -> ExponentiationExpr
  | left=BinaryExpression '<' right=BinaryExpression                      -> RelationalExpr
  | left=BinaryExpression '>' right=BinaryExpression                      -> RelationalExpr
  | left=BinaryExpression '<=' right=BinaryExpression                     -> RelationalExpr
  | left=BinaryExpression '>=' right=BinaryExpression                     -> RelationalExpr
  | left=BinaryExpression 'instanceof' right=BinaryExpression             -> InstanceOfExpr
  | [In] left=BinaryExpression 'in' right=BinaryExpression                -> InExpr
  | [In && !StartWithLet] left=(ClassPrivateRef -> IdentExpr as Expr) 'in' right=BinaryExpression  -> InExpr
  | [!NoAs] left=BinaryExpression .noLineBreak 'as' Type<+NoQuest>        -> TsAsExpr
  | [!NoAs] left=BinaryExpression .noLineBreak 'as' ('const' -> TsConst)  -> TsAsConstExpr  # TS 3.4
  | [!NoSatisfies] left=BinaryExpression .noLineBreak 'satisfies' Type<+NoQuest>  -> TsSatisfiesExpr
  | left=BinaryExpression '==' right=BinaryExpression                     -> EqualityExpr
  | left=BinaryExpression '!=' right=BinaryExpression                     -> EqualityExpr
  | left=BinaryExpression '===' right=BinaryExpression                    -> EqualityExpr
  | left=BinaryExpression '!==' right=BinaryExpression                    -> EqualityExpr
  | left=BinaryExpression '&' right=BinaryExpression                      -> BitwiseAND
  | left=BinaryExpression '^' right=BinaryExpression                      -> BitwiseXOR
  | left=BinaryExpression '|' right=BinaryExpression                      -> BitwiseOR
  | left=BinaryExpression '&&' right=BinaryExpression                     -> LogicalAND
  | left=BinaryExpression '||' right=BinaryExpression                     -> LogicalOR
  | left=BinaryExpression '??' right=BinaryExpression                     -> CoalesceExpr
;

ConditionalExpression<In, Yield, Await> -> Expr /* interface */:
    BinaryExpression
  | cond=BinaryExpression '?' .beforeColon then=AssignmentExpression<+In> ':' .falseBranch else=AssignmentExpression
        -> ConditionalExpr
;

AssignmentExpression<In, Yield, Await> -> Expr /* interface */:
    ConditionalExpression
  | [Yield && !StartWithLet] YieldExpression
  | [!StartWithLet] ArrowFunction
  | [!StartWithLet] AsyncArrowFunction
  | left=LeftHandSideExpression '=' .assignedValue right=AssignmentExpression                 -> AssignmentExpr
  | left=LeftHandSideExpression AssignmentOperator .assignedValue right=AssignmentExpression  -> AssignmentExpr
;

AssignmentOperator -> AssignmentOperator:
    '*='
  | '/='
  | '%='
  | '+='
  | '-='
  | '<<='
  | '>>='
  | '>>>='
  | '&='
  | '^='
  | '|='
  | '**='
  | '??='
  | '||='
  | '&&='
;

CommaExpression<In, Yield, Await> -> CommaExpr:
    left=Expression ',' .nextOperand right=AssignmentExpression ;

%interface Expr;

Expression<In, Yield, Await> -> Expr /* interface */:
    AssignmentExpression
  | CommaExpression
;

# A.3 Statements

%interface Stmt, Decl;

Statement<Yield, Await> -> Stmt /* interface */:
    BlockStatement
  | VariableStatement
  | EmptyStatement
  | ExpressionStatement
  | IfStatement
  | BreakableStatement
  | ContinueStatement
  | BreakStatement
  | ReturnStatement
  | WithStatement
  | LabelledStatement
  | ThrowStatement
  | TryStatement
  | DebuggerStatement
;

Declaration<Yield, Await> -> Decl /* interface */:
    HoistableDeclaration
  | ClassDeclaration
  | LexicalDeclaration<+In>
  | TypeAliasDeclaration
  | NamespaceDeclaration
  | InterfaceDeclaration
  | EnumDeclaration
  | ImportAliasDeclaration
  | AmbientDeclaration
;

HoistableDeclaration<Default> -> Decl /* interface */:
    FunctionDeclaration
  | GeneratorDeclaration
  | AsyncFunctionDeclaration
  | AsyncGeneratorDeclaration
;

BreakableStatement<Yield, Await> -> Stmt /* interface */:
    IterationStatement
  | SwitchStatement
;

BlockStatement<Yield, Await>:
    Block ;

Block<Yield, Await> -> Block:
    '{' .recoveryScope list=StatementList? list+=(SyntaxError -> StmtListItem)? '}' ;

StatementList<Yield, Await>:
    StatementListItem
  | StatementList StatementListItem
;

%interface StmtListItem, BindingPattern, PropertyPattern, ElementPattern, CaseClause;

StatementListItem<Yield, Await> -> StmtListItem /* interface */:
    Statement
  | Declaration
  | error ';' -> SyntaxProblem
;

LexicalDeclaration<In, Yield, Await> -> LexicalDecl:
    LetOrConst BindingList ';'
  | UsingKind UsingBindingList ';'
;

UsingKind<Await>:
    UsingKeyword
  | [Await] AwaitUsingKeyword
;

# No line break may follow using: "using\nx = 1" is two statements.
UsingKeyword -> Using:
    'using' .afterUsing (?= StartOfUsingBinding) ;

AwaitUsingKeyword -> AwaitUsing:
    'await' 'using' .afterUsing (?= StartOfUsingBinding) ;

# After using, as and satisfies are binding names, and so is of when '=', ';' or ':' follows:
# "for (using of = x;;)" declares of, while "for (using of x)" iterates over x.
StartOfUsingBinding:
    'as' | 'satisfies'
  | 'of' .noInsertedSemicolon ('=' | ';' | ':')
;

UsingBindingList<In, Yield, Await>:
    UsingBinding
  | UsingBindingList ',' UsingBinding
;

# Resources are bound to identifiers, never to patterns.
UsingBinding<In, Yield, Await> -> LexicalBinding:
    BindingIdentifier ExclToken? TypeAnnotationopt Initializeropt ;

LetOrConst:
    'let'    -> Let
  | 'const'  -> Const
;

BindingList<In, Yield, Await>:
    LexicalBinding
  | BindingList ',' LexicalBinding
;

# On the next line, '!' starts an expression statement.
ExclToken -> TsExclToken:
    .noLineBreak '!' ;

# Patterns need a value, except in declaration files: "export const {a}: T;".
LexicalBinding<In, Yield, Await> -> LexicalBinding:
    BindingIdentifier ExclToken? TypeAnnotationopt Initializeropt
  | BindingPattern TypeAnnotationopt Initializer
  | BindingPattern TypeAnnotation
;

VariableStatement<Yield, Await> -> VarStmt:
    'var' VariableDeclarationList<+In> ';' ;

VariableDeclarationList<In, Yield, Await>:
    VariableDeclaration
  | VariableDeclarationList ',' VariableDeclaration
;

VariableDeclaration<In, Yield, Await> -> VarDecl:
    BindingIdentifier ExclToken? TypeAnnotationopt Initializeropt
  | BindingPattern TypeAnnotationopt Initializer
  | BindingPattern TypeAnnotation
;

BindingPattern<Yield, Await> -> BindingPattern /* interface */:
    ObjectBindingPattern
  | ArrayBindingPattern
;

ObjectBindingPattern<Yield, Await> -> ObjectPattern:
    '{' .recoveryScope BindingRestElementopt '}'
  | '{' .recoveryScope (PropertyPattern separator ',')+ (',' BindingRestElementopt)? '}'
;

ElementElision:
    list+=(',' -> NoElement as ElementPattern)
  | Elision list+=(',' -> NoElement as ElementPattern)
;

ArrayBindingPattern<Yield, Await> -> ArrayPattern:
    '[' ElementElisionopt ArrayRestElementopt ']'
  | '[' ElementPatternList ']'
  | '[' ElementPatternList ',' ElementElisionopt ArrayRestElementopt ']'
;

ElementPatternList<Yield, Await>:
    BindingElisionElement
  | ElementPatternList ',' BindingElisionElement
;

BindingElisionElement<Yield, Await>:
    Elision? list+=ElementPattern ;

PropertyPattern<Yield, Await> -> PropertyPattern /* interface */:
    SingleNameBinding
  | PropertyName ':' ElementPattern -> PropertyBinding
  | SyntaxError
;

ElementPattern<Yield, Await> -> ElementPattern /* interface */:
    SingleNameBinding
  | BindingPattern Initializeropt<+In> -> ElementBinding
  | SyntaxError
;

SingleNameBinding<Yield, Await> -> SingleNameBinding:
    (IdentifierReference -> NameIdent) Initializeropt<+In> ;

BindingRestElement -> BindingRestElement:
    '...' BindingIdentifier ;

# In arrays, the rest element can be a pattern itself.
ArrayRestElement<Yield, Await> -> BindingRestElement:
    '...' BindingIdentifier
  | '...' BindingPattern
;

EmptyStatement -> EmptyStmt:
    ';' .emptyStatement ;

# An expression statement starting with "let" cannot continue with as or satisfies: "let as = 1"
# declares a variable named as.
ExpressionStatement<Yield, Await> -> ExprStmt:
    Expression<+In, +NoFuncClass, +NoObjLiteral, +NoLet> ';'
  | Expression<+In, +StartWithLet, +NoAs, +NoSatisfies> ';'
;

%right 'else';

IfStatement<Yield, Await> -> IfStmt:
    'if' '(' Expression<+In> ')' then=StatementOrFunction 'else' else=StatementOrFunction
  | 'if' '(' Expression<+In> ')' then=StatementOrFunction %prec 'else'
;

# Function declarations as labelled items or if branches are only allowed in non-strict code,
# which is checked by a later pass.
StatementOrFunction<Yield, Await> -> Stmt /* interface */:
    EmbeddedStatement
  | ('function' BindingIdentifier FormalParameters<~Yield, ~Await> FunctionBody<~Yield, ~Await> -> Func as Stmt)
;

# TypeScript allows enums as embedded statements, unlike its other declarations.
EmbeddedStatement<Yield, Await> -> Stmt /* interface */:
    Statement
  | (('const' -> TsConst)? 'enum' BindingIdentifier EnumBody -> TsEnum as Stmt)
;

%interface IterationStmt;

IterationStatement<Yield, Await> -> IterationStmt /* interface */:
    'do' EmbeddedStatement 'while' '(' Expression<+In> ')' ';' .doWhile  -> DoWhileStmt
  | 'while' '(' Expression<+In> ')' EmbeddedStatement                    -> WhileStmt
  | 'for' '(' var=Expression<~In, +NoLet>? ';' .forSC ForCondition
          ';' .forSC ForFinalExpression ')' EmbeddedStatement -> ForStmt
  | 'for' '(' var=Expression<~In, +StartWithLet, +NoAs, +NoSatisfies> ';' .forSC ForCondition
          ';' .forSC ForFinalExpression ')' EmbeddedStatement -> ForStmt
  | 'for' '(' ('var' -> Var) VariableDeclarationList<~In> ';' .forSC ForCondition
          ';' .forSC ForFinalExpression ')' EmbeddedStatement -> ForStmtWithVar
  | 'for' '(' LetOrConst BindingList<~In> ';' .forSC ForCondition
          ';' .forSC ForFinalExpression ')' EmbeddedStatement -> ForStmtWithVar
  | 'for' '(' UsingKeyword UsingBindingList<~In> ';' .forSC ForCondition
          ';' .forSC ForFinalExpression ')' EmbeddedStatement -> ForStmtWithVar
  | [Await] 'for' '(' AwaitUsingKeyword UsingBindingList<~In> ';' .forSC ForCondition
          ';' .forSC ForFinalExpression ')' EmbeddedStatement -> ForStmtWithVar
  | 'for' '(' var=LeftHandSideExpression<+NoLet>
          'in' object=Expression<+In> ')' EmbeddedStatement -> ForInStmt
  | 'for' '(' var=LeftHandSideExpression<+StartWithLet>
          'in' object=Expression<+In> ')' EmbeddedStatement -> ForInStmt
  | 'for' '(' var=AssertedTarget
          'in' object=Expression<+In> ')' EmbeddedStatement -> ForInStmt
  | 'for' '(' ('var' -> Var) ForBinding
          'in' object=Expression<+In> ')' EmbeddedStatement -> ForInStmtWithVar
  # Non-strict web compatibility (ECMA-262 Annex B) allows initializers on var bindings in
  # for-in heads; strict mode is checked in a later pass.
  | 'for' '(' ('var' -> Var) (BindingIdentifier ExclToken? TypeAnnotationopt Initializer<~In> -> ForBinding)
          'in' object=Expression<+In> ')' EmbeddedStatement -> ForInStmtWithVar
  | 'for' '(' ForDeclaration
          'in' object=Expression<+In> ')' EmbeddedStatement -> ForInStmtWithVar
  # (.forOfTarget lets a line break separate the target from of, as in "for (using\nof x)".)
  | 'for' ([Await] 'await' -> Await)? '(' var=LeftHandSideExpression<+NoLet, +NoAsync>
          .forOfTarget 'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmt
  | 'for' ([Await] 'await' -> Await)? '(' var=((('async' -> ReferenceIdent) -> IdentExpr) -> Expr /* interface */) (?= !StartOfAsyncArrowFunction)
          .forOfTarget 'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmt
  | 'for' ([Await] 'await' -> Await)? '(' var=AssertedTarget
          .forOfTarget 'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmt
  | 'for' ([Await] 'await' -> Await)? '(' ('var' -> Var) ForBinding
          'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmtWithVar
  | 'for' ([Await] 'await' -> Await)? '(' ForDeclaration
          'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmtWithVar
  | 'for' ([Await] 'await' -> Await)? '(' UsingKeyword (BindingIdentifier<+WithoutOf> -> ForBinding)
          'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmtWithVar
  | [Await] 'for' ('await' -> Await)? '(' AwaitUsingKeyword (BindingIdentifier -> ForBinding)
          'of' iterable=AssignmentExpression<+In> ')' EmbeddedStatement -> ForOfStmtWithVar
;

# In TypeScript, the target of a for-in or for-of loop can be under type assertions, as in
# "for (x as T of y)". A later pass checks what is under them.
AssertedTarget<Yield, Await> -> Expr /* interface */:
    left=BinaryExpression<~In, +NoLet> .noLineBreak 'as' Type<+NoQuest>         -> TsAsExpr
  | left=BinaryExpression<~In, +NoLet> .noLineBreak 'satisfies' Type<+NoQuest>  -> TsSatisfiesExpr
  | (?= !StartOfArrowFunction) '<' Type '>' UnaryExpression                     -> TsCastExpr
;

ForDeclaration<Yield, Await>:
    LetOrConst ForBinding ;

ForBinding<Yield, Await> -> ForBinding:
    BindingIdentifier
  | BindingPattern
;

# An omitted condition or final expression has no node.
ForCondition<Yield, Await>:
    %empty
  | Expression<+In>  -> ForCondition
;

ForFinalExpression<Yield, Await>:
    %empty
  | Expression<+In>  -> ForFinalExpr
;

ContinueStatement -> ContinueStmt:
    'continue' ';'
  | 'continue' .restrictedOperand LabelIdentifier ';'
;

BreakStatement -> BreakStmt:
    'break' ';'
  | 'break' .restrictedOperand LabelIdentifier ';'
;

ReturnStatement<Yield, Await> -> ReturnStmt:
    'return' ';'
  | 'return' .restrictedOperand Expression<+In> ';'
;

WithStatement<Yield, Await> -> WithStmt:
    'with' '(' Expression<+In> ')' EmbeddedStatement ;

SwitchStatement<Yield, Await> -> SwitchStmt:
    'switch' '(' Expression<+In> ')' CaseBlock ;

CaseBlock<Yield, Await> -> Block:
    '{' .recoveryScope CaseClausesopt '}' ;

CaseClauses<Yield, Await>:
    CaseClause
  | CaseClauses CaseClause
;

CaseClause<Yield, Await> -> CaseClause /* interface */:
    'case' .beforeColon (Expression<+In> -> Cond) ':' StatementList?  -> Case
  | 'default' ':' StatementList?                         -> Default
;

LabelledStatement<Yield, Await> -> LabelledStmt:
    LabelIdentifier ':' StatementOrFunction ;

ThrowStatement<Yield, Await> -> ThrowStmt:
    'throw' .restrictedOperand Expression<+In> ';' ;

TryStatement<Yield, Await> -> TryStmt:
    'try' Block Catch
  | 'try' Block Catch? Finally
;

Catch<Yield, Await> -> Catch:
    'catch' ('(' CatchParameter ')')? Block ;

Finally<Yield, Await> -> Finally:
    'finally' Block ;

CatchParameter<Yield, Await>:
    BindingIdentifier TypeAnnotation?
  | BindingPattern TypeAnnotation?
;

DebuggerStatement -> DebuggerStmt:
    'debugger' ';' ;

# A.4 Functions and Classes

%interface ClassElement, MethodDefinition;

FunctionDeclaration<Default> -> Func:
    'function' BindingIdentifier FormalParameters<~Yield, ~Await> FunctionBody<~Yield, ~Await>
  | [Default] 'function' FormalParameters<~Yield, ~Await> FunctionBody<~Yield, ~Await>
;

FunctionExpression -> FuncExpr:
    'function' BindingIdentifier? FormalParameters<~Yield, ~Await> FunctionBlock<~Yield, ~Await> ;

UniqueFormalParameters<Yield, Await>:
    FormalParameters ;

%flag WithBody = false;

# Overloads and ambient functions have no body.
FunctionBody<Yield, Await, WithBody>:
    FunctionBlock
  | [!WithBody] ';'
;

FunctionBlock<Yield, Await> -> Body:
    '{' .recoveryScope list=StatementList? list+=(SyntaxError -> StmtListItem)? '}' ;

ArrowFunction<In> -> ArrowFunc:
    BindingIdentifier .noLineBreak ('=>' -> FnArrow) .arrowBody ConciseBody
  | (?= StartOfArrowFunction) FormalParameters<~Yield, ~Await> .noLineBreak ('=>' -> FnArrow) .parenArrowBody ConciseBody
;

ArrowParameters:
    BindingIdentifier
  | FormalParameters<~Yield, ~Await>
;

ConciseBody<In>:
    AssignmentExpression<~Yield, ~Await, +NoObjLiteral> -> ConciseBody
  | FunctionBlock<~Yield, ~Await>
  | SyntaxError
;

# In TypeScript, an arrow function with a return type that starts where an expression followed
# by a colon can start must be followed by a colon too: "a ? (b) : c => d" has a parenthesized
# expression, and "a ? (b): c => d : e" an arrow function. Such positions are the true branches of
# conditional expressions and case clauses (.beforeColon), and, when the enclosing expression starts
# at one, its false branch (.falseBranch), assigned value (.assignedValue), next comma operand
# (.nextOperand), yield operand (.yieldValue, .delegatedValue), and arrow function body
# (.arrowBody, .parenArrowBody, .asyncArrowBody, .checkedBody). The token stream inserts checkColon
# after the arrow of a typed arrow function starting at such a position.
#
# JavaScript has no return types: at such a position, the colon after the parameters always ends an
# expression, and the token stream stops the lookahead there (.beforeReturnType). In
# "a ? b ? (c) : d => e : f", TypeScript takes (c): d => e for an arrow function.
StartOfArrowFunction:
    BindingIdentifier '=>'
  | TypeParameters? ParameterList<~Yield, ~Await> '=>'
  | TypeParameters? ParameterList<~Yield, ~Await> .beforeReturnType TypeAnnotation '=>' .afterReturnType (checkColon .checkedBody ConciseBody<+In> ':')? %prec resolveShift
;

# The same after async, with await expressions in the body.
StartOfAsyncArrowFunction:
    BindingIdentifier '=>'
  | TypeParameters? ParameterList<~Yield, ~Await> '=>'
  | TypeParameters? ParameterList<~Yield, ~Await> .beforeReturnType TypeAnnotation '=>' .afterReturnType (checkColon .checkedBody AsyncConciseBody<+In> ':')? %prec resolveShift
;

AsyncArrowFunction<In> -> AsyncArrowFunc:
    'async' .afterAsync .startOfAsyncArrow .noLineBreak (?= StartOfAsyncArrowFunction) ArrowParameters .noLineBreak ('=>' -> FnArrow) .asyncArrowBody AsyncConciseBody ;

# AsyncArrowHead :
#      'async' .noLineBreak ArrowFormalParameters<~Yield, +Await> ;

AsyncConciseBody<In>:
    AssignmentExpression<~Yield, +Await, +NoObjLiteral> -> ConciseBody
  | FunctionBlock<~Yield, +Await>
;

MethodDefinition<Yield, Await, WithBody> -> MethodDefinition /* interface */:
    PropertyName ('?' | '!')? UniqueFormalParameters<~Yield, ~Await> FunctionBody<~Yield, ~Await> -> Method
  | GeneratorMethod
  | AsyncMethod
  | AsyncGeneratorMethod
  | 'get' PropertyName GetterParameters TypeAnnotationopt FunctionBody<~Yield, ~Await>  -> Getter
  | 'set' PropertyName SetterParameters FunctionBody<~Yield, ~Await>                    -> Setter
;

# Accessors can declare the type of this (TS).
GetterParameters -> Parameters:
    '(' (('this' TypeAnnotation? -> TsThisParameter as Parameter) ','?)? ')' ;

# A trailing comma after a setter parameter is not in ECMA-262, but V8 and tsc accept it.
SetterParameters -> Parameters:
    '(' (('this' TypeAnnotation? -> TsThisParameter as Parameter) ',')? Parameter<~Yield, ~Await, +WithoutThis> ','? ')' ;

GeneratorMethod<Yield, Await, WithBody> -> GeneratorMethod:
    '*' PropertyName ('?' | '!')? UniqueFormalParameters<+Yield, ~Await> GeneratorBody ;

GeneratorDeclaration<Default> -> Generator:
    'function' '*' BindingIdentifier FormalParameters<+Yield, ~Await> GeneratorBody
  | [Default] 'function' '*' FormalParameters<+Yield, ~Await> GeneratorBody
;

GeneratorExpression -> GeneratorExpr:
    'function' '*' BindingIdentifier /* no yield*/? FormalParameters<+Yield, ~Await> FunctionBlock<+Yield, ~Await> ;

GeneratorBody<WithBody>:
    FunctionBody<+Yield, ~Await> ;

YieldExpression<In, Await> -> Yield:
    'yield'
  | 'yield' .afterYield .noLineBreak .yieldValue AssignmentExpression<+Yield>
  | 'yield' .afterYield .noLineBreak '*' .delegatedValue AssignmentExpression<+Yield>
;

AsyncMethod<Yield, Await, WithBody> -> AsyncMethod:
    'async' .afterAsync .noLineBreak PropertyName ('?' | '!')? UniqueFormalParameters<~Yield, +Await> AsyncFunctionBody ;

AsyncFunctionDeclaration<Default> -> AsyncFunc:
    'async' .afterAsync .noLineBreak 'function' BindingIdentifier FormalParameters<~Yield, +Await> AsyncFunctionBody
  | [Default] 'async' .afterAsync .noLineBreak 'function' FormalParameters<~Yield, +Await> AsyncFunctionBody
;

AsyncFunctionExpression -> AsyncFuncExpr:
    'async' .afterAsync .noLineBreak 'function' BindingIdentifier /* no await*/? FormalParameters<~Yield, +Await> FunctionBlock<~Yield, +Await> ;

AsyncFunctionBody<WithBody>:
    FunctionBody<~Yield, +Await> ;

AsyncGeneratorMethod<Yield, Await, WithBody> -> AsyncGeneratorMethod:
    'async' .afterAsync .noLineBreak '*' PropertyName ('?' | '!')? UniqueFormalParameters<+Yield, +Await> AsyncGeneratorBody ;

AsyncGeneratorDeclaration<Default> -> AsyncGeneratorDeclaration:
    'async' .afterAsync .noLineBreak 'function' '*' BindingIdentifier FormalParameters<+Yield, +Await> AsyncGeneratorBody
  | [Default] 'async' .afterAsync .noLineBreak 'function' '*' FormalParameters<+Yield, +Await> AsyncGeneratorBody
;

AsyncGeneratorExpression -> AsyncGeneratorExpression:
    'async' .afterAsync .noLineBreak 'function' '*' BindingIdentifier? FormalParameters<+Yield, +Await> FunctionBlock<+Yield, +Await> ;

AsyncGeneratorBody<WithBody>:
    FunctionBody<+Yield, +Await> ;

AwaitExpression<Yield> -> AwaitExpr:
    'await' UnaryExpression<+Await> ;

ClassDeclaration<Yield, Await, Default> -> Decl /* interface */:
    Modifiers? 'class' BindingIdentifier<+WithoutImplements> TypeParametersopt ClassTail -> Class
  | [Default] Modifiers? 'class' TypeParametersopt ClassTail                             -> Class
;

ClassExpression<Yield, Await> -> ClassExpr:
    Modifiers? 'class' BindingIdentifier<+WithoutImplements>? TypeParameters? ClassTail ;

ClassTail<Yield, Await>:
    ClassHeritage ClassBody ;

ClassHeritage<Yield, Await>:
    ClassExtendsClause? ImplementsClause? ;

StartOfExtendsTypeRef:
    HeritageTypeReference ('implements' | '{') ;

ClassExtendsClause<Yield, Await> -> Extends:
    'extends' (?= StartOfExtendsTypeRef) HeritageTypeReference
  | 'extends' (?= !StartOfExtendsTypeRef) LeftHandSideExpression
  | 'extends' (?= !StartOfExtendsTypeRef) LeftHandSideExpression TypeArguments
;

ImplementsClause -> TsImplementsClause:
    'implements' (HeritageTypeReference separator ',')+ ;

ClassBody<Yield, Await> -> ClassBody:
    '{' .recoveryScope ClassElementList? '}' ;

ClassElementList<Yield, Await>:
    ClassElement
  | ClassElementList ClassElement
;

%interface Modifier;

%flag WithDeclare = false;
%flag WithoutStatic = false;

Modifier<WithDeclare, WithoutStatic, Yield, Await> -> Modifier /* interface */:
    AccessibilityModifier
  | Decorator
  | [!WithoutStatic] StaticModifier
  | 'abstract' .afterModifier               -> TsAbstract
  | 'override' .afterModifier               -> TsOverride
  | 'readonly' .afterModifier               -> TsReadonly
  | 'accessor' .afterModifier               -> Accessor
  | [WithDeclare] 'declare' .afterModifier  -> TsDeclare
;

StaticModifier -> Modifier /* interface */:
    'static' .afterModifier  -> Static ;

Modifiers<WithDeclare, WithoutStatic, Yield, Await>:
    Modifier
  | Modifiers Modifier
;

# The modifiers of a class member once they include static. A second static is the name of the
# member: "static static" is a field, also when another member follows on the next line.
StaticModifiers<Yield, Await>:
    Modifiers<+WithDeclare, +WithoutStatic>? StaticModifier
  | StaticModifiers Modifier<+WithDeclare, +WithoutStatic>
;

ClassElement<Yield, Await> -> ClassElement /* interface */:
    (Modifiers<+WithDeclare, +WithoutStatic> | StaticModifiers)? MethodDefinition  -> MemberMethod
  | (Modifiers<+WithDeclare, +WithoutStatic> | StaticModifiers)? FieldDefinition   -> MemberVar
  | IndexSignature<+WithDeclare> (';' | ',')   -> TsIndexMemberDecl
  | ClassStaticBlock
  | ';' -> EmptyDecl
  | SyntaxError ';'
;

FieldDefinition<Yield, Await>:
    PropertyName (('?' -> TsOptional) | .noLineBreak '!')? TypeAnnotationopt Initializeropt<+In> ';' ;

ClassStaticBlock -> StaticBlock:
    'static' ClassStaticBlockBody ;

ClassStaticBlockBody -> Body:
    '{' .recoveryScope list=StatementList<~Yield, +Await>? list+=(SyntaxError -> StmtListItem)? '}' ;

# A.5 Scripts and Modules

%interface ModuleItem, NamedImport, ExportElement;

Module -> File:
    ModuleBodyopt<+Await> ;

# Scripts have no imports or exports, and await is an identifier at their top level.
Script -> File:
    ScriptItemList? ;

ScriptItemList:
    ScriptItem
  | ScriptItemList ScriptItem
;

ScriptItem -> ModuleItem /* interface */:
    StatementListItem<~Yield, ~Await> ;

ModuleBody<Await>:
    ModuleItemList ;

ModuleItemList<Await>:
    ModuleItem
  | ModuleItemList ModuleItem
;

ModuleItem<Await> -> ModuleItem /* interface */:
    ImportDeclaration
  | ImportRequireDeclaration
  | ExportDeclaration
  | StatementListItem<~Yield>
;

ImportDeclaration -> ImportDecl:
    'import' (?= !StartOfTypeImport) ImportClause<+WithoutSource> FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= StartOfTypeImport) ('type' -> TsTypeOnly) ImportClause FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= !StartOfTypeImport) ('source' -> NameIdent) FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= !StartOfTypeImport) ('source' -> NameIdent) ',' NameSpaceImport FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= !StartOfTypeImport) ('source' -> NameIdent) ',' NamedImports FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= !StartOfTypeImport) ('defer' -> ImportPhase) NameSpaceImport FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= !StartOfTypeImport) ('source' -> ImportPhase) ImportedBinding<+WithoutFrom> FromClause (.noLineBreak AssertClause)? ';'
  | 'import' (?= !StartOfTypeImport) ('source' -> ImportPhase) ('from' -> NameIdent) FromClause (.noLineBreak AssertClause)? ';'
  | 'import' ModuleSpecifier (.noLineBreak AssertClause)? ';'
;

# Import attributes; the older "assert" form has no line break before it.
AssertClause -> AssertClause:
    'assert' '{' ((AssertEntry separator ',')+ ','?)? '}'
  | 'with' '{' ((AssertEntry separator ',')+ ','?)? '}'
;

AssertEntry -> AssertEntry:
    AssertionKey ':' StringLiteral ;

AssertionKey -> AssertionKey:
    IdentifierName
  | StringLiteral
;

# In "import type from from 'm'" and "import type from = A", type is a modifier.
StartOfTypeImport:
    'type' ('*' | '{' | IdentifierName<+WithoutFrom> | 'from' ('from' | '=')) ;

ImportRequireDeclaration -> TsImportRequireDecl:
    ('export' -> TsExport)? 'import' (?= !StartOfTypeImport) BindingIdentifier '=' 'require' '(' ModuleSpecifier ')' ';'
  | ('export' -> TsExport)? 'import' (?= StartOfTypeImport) ('type' -> TsTypeOnly) BindingIdentifier '=' 'require' '(' ModuleSpecifier ')' ';'
;

ImportClause<WithoutSource>:
    ImportedDefaultBinding
  | NameSpaceImport
  | NamedImports
  | ImportedDefaultBinding ',' NameSpaceImport
  | ImportedDefaultBinding ',' NamedImports
;

ImportedDefaultBinding<WithoutSource>:
    ImportedBinding ;

NameSpaceImport -> NameSpaceImport:
    '*' 'as' ImportedBinding ;

FromClause:
    'from' ModuleSpecifier ;

NamedImports -> NamedImports:
    '{' '}'
  | '{' (NamedImport separator ',')+ ','? '}'
;

NamedImport -> NamedImport /* interface */:
    (IdentifierNameRef<+WithoutType, +WithoutKeywords, +WithoutNew> -> NameIdent)  -> ImportSpec
  | IdentifierNameRef<+WithoutType> 'as' ImportedBinding               -> ImportSpec
  | (StringLiteral -> Literal) 'as' ImportedBinding                    -> ImportSpec
  | (?= !StartOfTypeOnlySpec) (('type' -> ReferenceIdent) -> NameIdent) -> ImportSpec
  | (?= !StartOfTypeOnlySpec) ('type' -> ReferenceIdent) 'as' ImportedBinding -> ImportSpec
  | (?= StartOfTypeOnlySpec) ('type' -> TsTypeOnly) (IdentifierNameRef<+WithoutKeywords, +WithoutNew> -> NameIdent) -> ImportSpec
  | (?= StartOfTypeOnlySpec) ('type' -> TsTypeOnly) IdentifierNameRef 'as' ImportedBinding -> ImportSpec
  | (?= StartOfTypeOnlySpec) ('type' -> TsTypeOnly) (StringLiteral -> Literal) 'as' ImportedBinding -> ImportSpec
  | error                                                              -> SyntaxProblem
;

# A specifier starting with type is type-only when a name follows type, except in "type as x"
# and "type as as", which rename the import or export named type.
StartOfTypeOnlySpec:
    'type' (IdentifierName<+WithoutAs> | StringLiteral)
  | 'type' 'as' (',' | '}')
  | 'type' 'as' 'as' (IdentifierName | StringLiteral)
;

ModuleSpecifier -> ModuleSpec:
    StringLiteral ;

ImportedBinding<WithoutFrom, WithoutSource>:
    BindingIdentifier ;

ExportDeclaration<Await> -> ModuleItem /* interface */:
    'export' ('type' -> TsTypeOnly)? '*' ('as' ModuleExportName)? FromClause (.noLineBreak AssertClause)? ';'  -> ExportDecl
  | 'export' ('type' -> TsTypeOnly)? ExportClause FromClause (.noLineBreak AssertClause)? ';'                 -> ExportDecl
  | 'export' ('type' -> TsTypeOnly)? ExportClause ';'                                                         -> ExportDecl
  | 'export' VariableStatement<~Yield>                                                                        -> ExportDecl
  | Modifiers<~Yield>? 'export' Declaration<~Yield>                                                           -> ExportDecl
  | 'export' 'default' HoistableDeclaration<+Default>                                                         -> ExportDefault
  | Modifiers<~Yield>? 'export' 'default' ClassDeclaration<~Yield, +Default>                                  -> ExportDefault
  | 'export' 'default' DefaultInterface                                                                       -> ExportDefault
  | 'export' 'default' AssignmentExpression<+In, ~Yield, +NoFuncClass> ';'                                    -> ExportDefault
  | 'export' '=' AssignmentExpression<+In, ~Yield> ';'                                                        -> TsExportAssignment
  | 'export' 'as' 'namespace' BindingIdentifier ';'                                                           -> TsNamespaceExportDecl
;

DefaultInterface -> Decl /* interface */:
    'interface' BindingIdentifier TypeParametersopt InterfaceExtendsClause? ObjectType -> TsInterface ;

ExportClause -> ExportClause:
    '{' '}'
  | '{' (ExportElement separator ',')+ ','? '}'
;

ExportElement -> ExportElement /* interface */:
    (IdentifierNameRef<+WithoutType> -> NameIdent)                    -> ExportSpec
  | IdentifierNameRef<+WithoutType> 'as' ModuleExportName             -> ExportSpec
  | (StringLiteral -> Literal) ('as' ModuleExportName)?               -> ExportSpec
  | (?= !StartOfTypeOnlySpec) (('type' -> ReferenceIdent) -> NameIdent) -> ExportSpec
  | (?= !StartOfTypeOnlySpec) ('type' -> ReferenceIdent) 'as' ModuleExportName -> ExportSpec
  | (?= StartOfTypeOnlySpec) ('type' -> TsTypeOnly) (IdentifierNameRef -> NameIdent) -> ExportSpec
  | (?= StartOfTypeOnlySpec) ('type' -> TsTypeOnly) IdentifierNameRef 'as' ModuleExportName -> ExportSpec
  | (?= StartOfTypeOnlySpec) ('type' -> TsTypeOnly) (StringLiteral -> Literal) ('as' ModuleExportName)? -> ExportSpec
  | error                                                             -> SyntaxProblem
;

# Strings name exports that are not identifiers. Only re-exports (with a from clause) can refer
# to a string; a later pass checks that.
ModuleExportName:
    IdentifierNameDecl
  | (StringLiteral -> Literal)
;

# ES next: https://github.com/tc39/proposal-decorators

%interface Decorator;

# Non-null assertions and type arguments can follow a name or a call. '<' always starts type
# arguments here, so the parser does not run the lookahead. It is there because the type arguments
# of a call (see Arguments) have it, too.
Decorator<Yield, Await> -> Decorator /* interface */:
    '@' DecoratorMemberExpression                            -> DecoratorExpr
  | '@' DecoratorMemberExpression (?= StartOfParametrizedCall) TypeArguments  -> DecoratorExpr
  | '@' ('(' Expression<+In> ')' -> Parenthesized)           -> DecoratorExpr
  | '@' DecoratorCallExpression                              -> DecoratorCall
  | '@' DecoratorCallExpression (?= StartOfParametrizedCall) TypeArguments  -> DecoratorCall
;

DecoratorMemberExpression<Yield, Await>:
    IdentifierReference
  | DecoratorMemberExpression '.' (IdentifierName -> ReferenceIdent)
  | DecoratorMemberExpression '.' ClassPrivateRef
  | DecoratorMemberExpression ExclToken
;

DecoratorCallExpression<Yield, Await>:
    DecoratorMemberExpression Arguments ExclToken* ;

# Extensions

# JSX (see https://facebook.github.io/jsx/)

%interface JSXAttribute, JSXAttributeValue, JSXChild;

JSXElement<Yield, Await> -> JSXElement:
    JSXSelfClosingElement
  | JSXOpeningElement JSXChild* JSXClosingElement
;

JSXSelfClosingElement<Yield, Await> -> JSXSelfClosingElement:
    '<' JSXElementName TypeArguments? JSXAttribute* '/' '>' ;

JSXOpeningElement<Yield, Await> -> JSXOpeningElement:
    '<' JSXElementName TypeArguments? JSXAttribute* '>' ;

JSXClosingElement -> JSXClosingElement:
    '<' '/' JSXElementName '>' ;

JSXFragment<Yield, Await> -> JSXFragment:
    '<' '>' JSXChild* '<' '/' '>' ;

JSXElementName -> JSXElementName:
    jsxIdentifier
  | jsxIdentifier ':' jsxIdentifier
  | JSXMemberExpression
;

JSXMemberExpression:
    jsxIdentifier '.' jsxIdentifier
  | JSXMemberExpression '.' jsxIdentifier
;

JSXAttribute<Yield, Await> -> JSXAttribute /* interface */:
    JSXAttributeName ('=' JSXAttributeValue)?               -> JSXNormalAttribute
  | '{' .recoveryScope '...' AssignmentExpression<+In> '}'  -> JSXSpreadAttribute
;

JSXAttributeName -> JSXAttributeName:
    jsxIdentifier
  | jsxIdentifier ':' jsxIdentifier
;

JSXAttributeValue<Yield, Await> -> JSXAttributeValue /* interface */:
    jsxStringLiteral                                  -> JSXLiteral
  | '{' .recoveryScope AssignmentExpression<+In> '}'  -> JSXExpr
  | JSXElement
  | JSXFragment
;

JSXChild<Yield, Await> -> JSXChild /* interface */:
    jsxText -> JSXText
  | JSXElement
  | JSXFragment
  | '{' .recoveryScope AssignmentExpressionopt<+In> '}'        -> JSXExpr
  | '{' .recoveryScope '...' AssignmentExpressionopt<+In> '}'  -> JSXSpreadExpr
;

# Typescript

# Note: yield and await do not apply to type contexts.

# A.1 Types

%interface TsType, TsTypeMember;

# NoQuest: a '?' or a word after the type belongs to the context, as in "x as T ? a : b",
# "x as T as U" and "for (x as T of y)".
%flag NoQuest = false;
# NoConditional: in the extends clause of a conditional type, which cannot be conditional.
%flag NoConditional = false;

Type<NoQuest, NoConditional> -> TsType /* interface */:
    UnionOrIntersectionOrPrimaryType %prec resolveShift
  | [!NoConditional] check=UnionOrIntersectionOrPrimaryType .noLineBreak 'extends' ext=Type<+NoQuest, +NoConditional> '?' truet=Type<~NoQuest> ':' falset=Type -> TsConditional
  | FunctionType
  | ConstructorType
  | AssertsType
  | TypePredicate
;

TypePredicate<NoQuest> -> TsTypePredicate:
    paramref=IdentifierNameRef<+WithoutAsserts> .noLineBreak 'is' Type                      -> TsTypePredicate
  | paramref=('asserts' -> ReferenceIdent) (?= StartOfIs) .noLineBreak 'is' Type<+NoQuest>  -> TsTypePredicate
;

# 3.7
AssertsType<NoQuest> -> TsAssertsType:
    'asserts' .afterAsserts .noLineBreak (?= !StartOfIs) ('this' -> This | AssertedName -> ReferenceIdent) ('is' Type)? ;

AssertedName<NoQuest>:
    [!NoQuest] IdentifierName<+WithoutKeywords, +WithoutNew>
  | [NoQuest] IdentifierName<+WithoutKeywords, +WithoutNew, +WithoutAs, +WithoutSatisfies, +WithoutOf>
;

StartOfIs:
    'is' ;

TypeParameters -> TsTypeParameters:
    '<' (TypeParameter separator ',')+ ','? '>' ;

TypeParameter -> TsTypeParameter:
    TypeParameterModifier* BindingIdentifier Constraint? ('=' Type)? ;

TypeParameterModifier:
    VarianceModifier
  | 'const' -> TsConst
;

VarianceModifier -> TsVarianceModifier:
    'in'
  | 'out'
;

Constraint -> TsTypeConstraint:
    'extends' Type ;

TypeArguments -> TsTypeArguments:
    '<' (Type separator ',')+ '>' ;

UnionOrIntersectionOrPrimaryType<NoQuest, NoConditional> -> TsType /* interface */:
    inner+=UnionOrIntersectionOrPrimaryType? '|' inner+=IntersectionOrPrimaryType -> TsUnionType
  | IntersectionOrPrimaryType %prec resolveShift
;

IntersectionOrPrimaryType<NoQuest, NoConditional> -> TsType /* interface */:
    inner+=IntersectionOrPrimaryType? '&' inner+=TypeOperator -> TsIntersectionType
  | TypeOperator
;

TypeOperator<NoQuest, NoConditional> -> TsType /* interface */:
    PrimaryType
  | 'keyof' TypeOperator                   -> TsKeyOfType
  | 'unique' TypeOperator                  -> TsUniqueType
  | 'readonly' TypeOperator                -> TsReadonlyType
  | [NoConditional] 'infer' (IdentifierName -> NameIdent) %prec resolveShift -> TsTypeVar
  | [NoConditional] 'infer' (IdentifierName -> NameIdent) InferConstraint -> TsTypeVar
  | [!NoConditional] 'infer' (IdentifierName -> NameIdent) (?= StartOfInferConditional) -> TsTypeVar
  | [!NoConditional] 'infer' (IdentifierName -> NameIdent) (?= !StartOfInferConditional) %prec resolveShift -> TsTypeVar
  | [!NoConditional] 'infer' (IdentifierName -> NameIdent) (?= !StartOfInferConditional) InferConstraint -> TsTypeVar
;

# "T extends infer U extends X ? A : B" constrains U, while "(infer U extends X ? A : B)"
# outside a conditional's extends clause is a conditional type.
InferConstraint -> TsTypeConstraint:
    'extends' Type<+NoConditional, +NoQuest> ;

StartOfInferConditional:
    'extends' Type<+NoConditional, +NoQuest> '?' ;

PrimaryType<NoQuest> -> TsType /* interface */:
    ParenthesizedType
  | PredefinedType
  | TypeReference
  | ObjectType
  | MappedType
  | ArrayType
  | IndexedAccessType
  | LiteralType
  | TupleType
  | TypeQuery
  | ImportType
  | 'this'                                      -> TsThisType
  | PrimaryType .noLineBreak '!'                -> TsNonNullableType
  | [!NoQuest] PrimaryType .sameLineInType '?'  -> TsNullableType
;

ParenthesizedType -> TsParenthesizedType:
    '(' (?= !StartOfFunctionType) Type ')' ;

# 2.0
LiteralType -> TsLiteralType:
    StringLiteral
  | '-'? NumericLiteral
  | 'null'
  | 'true'
  | 'false'
  | TemplateLiteralType
;

PredefinedType -> TsPredefinedType:
    'any'
  | 'unknown'
  | 'number'
  | 'boolean'
  | 'string'
  | 'symbol'
  | 'void'
  | 'bigint'
  | 'undefined'
  | 'never'
  | 'object'
;

TypeReference -> TsTypeReference:
    TypeName<+WithoutPredefinedTypes> .sameLineInType TypeArguments? %prec resolveShift ;

# In heritage clauses, type arguments can start on the next line.
HeritageTypeReference -> TsTypeReference:
    TypeName TypeArguments? ;

TypeName<WithoutPredefinedTypes> -> TsTypeName:
    ref+=IdentifierReference<~Yield, ~Await>
  | (NamespaceName -> TsNamespaceName) '.' ref+=IdentifierNameRef
;

NamespaceName<WithoutKeywords, WithoutNew>:
    ref+=IdentifierReference<~Yield, ~Await>
  | NamespaceName '.' ref+=IdentifierNameRef
;

ObjectType -> TsObjectType:
    '{' .recoveryScope (?= !StartOfMappedType) TypeBody? '}' ;

TypeBody:
    TypeMemberList
  | TypeMemberList ','
  | TypeMemberList ';'
;

TypeMemberList:
    TypeMember
  | TypeMemberList ';' TypeMember
  | TypeMemberList ',' TypeMember
;

TypeMember -> TsTypeMember /* interface */:
    PropertySignature
  | MethodSignature
  | CallSignature
  | ConstructSignature
  | IndexSignature<~Yield, ~Await>
  | AccessorSignature
  | SyntaxError
;

ArrayType<NoQuest> -> TsArrayType:
    PrimaryType .sameLineInType '[' ']' ;

# 2.1
IndexedAccessType<NoQuest> -> TsIndexedAccessType:
    left=PrimaryType .sameLineInType '[' index=Type ']' ;

# 2.1
StartOfMappedType:
    ('+' | '-') 'readonly'
  | 'readonly'? '[' IdentifierName 'in'
;

# 2.1
MappedType -> TsMappedType:
    '{' .recoveryScope (?= StartOfMappedType) (('+' | '-')? 'readonly')?
          '[' BindingIdentifier 'in' inType=Type<+NoQuest> ('as' asType=Type)? ']'
          (('+' | '-')? '?')? TypeAnnotationopt ';'? '}' ;

TupleType -> TsTupleType:
    '[' ((TupleElementType separator ',')+ ','?)? ']' ;

%interface TupleMember;

TupleElementType -> TupleMember:
    (?= !StartOfTupleElementName) Type
  | (?= StartOfTupleElementName) IdentifierName '?'? ':' Type                                  -> NamedTupleMember
  | '...' (?= !StartOfTupleElementName) Type                                                   -> TsRestType
  | '...' (?= StartOfTupleElementName) IdentifierName '?'? ':' (Type -> TsRestType as TsType)  -> NamedTupleMember
;

StartOfTupleElementName:
    IdentifierName '?'? ':' ;

# This lookahead rule disambiguates FunctionType vs ParenthesizedType
# productions by enumerating all prefixes of FunctionType that would
# lead to parse failure if interpreted as Type.
# (partially inspired by isUnambiguouslyStartOfFunctionType() in
# src/compiler/parser.ts)
StartOfFunctionType:
    Modifiers<~Yield, ~Await>? BindingIdentifier (':' | ',' | '?' | '=' | ')' '=>')
  | Modifiers<~Yield, ~Await>? BindingPattern<~Yield, ~Await> (':' | ',' | '?' | '=' | ')' '=>')
  | '...'
  | 'this' (':' | ',' | '?' | '=' | ')' '=>')
  | ')'
;

FunctionType<NoQuest> -> TsFuncType:
    TypeParameters? FunctionTypeParameterList<~Yield, ~Await> ('=>' -> FnArrow) Type ;

ConstructorType<NoQuest> -> TsConstructorType:
    ('abstract' -> TsAbstract)? 'new' TypeParameters? ParameterList<~Yield, ~Await> ('=>' -> FnArrow) Type ;

%left 'keyof' 'typeof' 'unique' 'readonly' 'infer';
%nonassoc 'is';
%nonassoc 'extends';

TypeQuery -> TsTypeQuery:
    'typeof' TypeQueryExpression .sameLineInType TypeArguments? %prec resolveShift ;

# 2.9
ImportType -> TsImportType:
    ImportTypeStart .sameLineInType TypeArguments? %prec resolveShift ;

ImportTypeStart -> TsImportTypeStart:
    ('typeof' -> TsTypeOf)? 'import' '(' Type (',' ImportTypeAttributes)? ')'
  | ImportTypeStart '.' IdentifierNameRef -> TsImportTypeStart
;

# Import attributes in types are wrapped in an object: "import('a', { with: { type: 'json' } })".
ImportTypeAttributes:
    '{' ((('with' | 'assert') ':' '{' ((AssertEntry separator ',')+ ','?)? '}') -> AssertClause) ','? '}' ;

TypeQueryExpression:
    IdentifierNameRef
  | TypeQueryExpression '.' IdentifierNameRef
  | TypeQueryExpression '.' ClassPrivateRef
;

PropertySignature -> TsPropertySignature:
    Modifiers<~Yield, ~Await>? PropertyName<+WithoutNew, ~Yield, ~Await> ('?' -> TsOptional)? TypeAnnotation?
  | Modifiers<~Yield, ~Await>? ((('new' -> NameIdent) -> LiteralPropertyName) -> PropertyName) ('?' -> TsOptional)? TypeAnnotation?
;

TypeAnnotation -> TsTypeAnnotation:
    ':' Type ;

FormalParameters<Yield, Await>:
    TypeParameters? ParameterList TypeAnnotation? ;

CallSignature -> TsCallSignature:
    TypeParameters? ParameterList<~Yield, ~Await> TypeAnnotation? ;

ParameterList<Yield, Await> -> Parameters:
    '(' ((Parameter separator ',')+ ','?)? ')' ;

FunctionTypeParameterList<Yield, Await> -> Parameters:
    '(' (?= StartOfFunctionType) ((Parameter separator ',')+ ','?)? ')' ;

%interface Parameter;

%flag WithoutThis = false;

# The decorators of a parameter run outside of the function, where await can be an operator.
Parameter<Yield, Await, WithoutThis> -> Parameter:
    Modifiers<+Await>? BindingIdentifier ('?' -> TsOptional)? TypeAnnotation?  -> DefaultParameter
  | Modifiers<+Await>? BindingPattern ('?' -> TsOptional)? TypeAnnotation?     -> DefaultParameter
  | Modifiers<+Await>? BindingIdentifier TypeAnnotation? Initializer<+In>      -> DefaultParameter
  | Modifiers<+Await>? BindingPattern TypeAnnotation? Initializer<+In>         -> DefaultParameter
  | Modifiers<+Await>? '...' (BindingIdentifier | BindingPattern) TypeAnnotation?  -> RestParameter
  | [!WithoutThis] ThisParameter
  | SyntaxError
;

# Without a type, this is typed from the context.
ThisParameter -> TsThisParameter:
    'this' TypeAnnotation? ;

%interface TsAccessibilityModifier;

AccessibilityModifier -> TsAccessibilityModifier:
    'public' .afterModifier     -> TsPublic
  | 'private' .afterModifier    -> TsPrivate
  | 'protected' .afterModifier  -> TsProtected
;

BindingIdentifierOrPattern<Yield, Await>:
    BindingIdentifier
  | BindingPattern
;

ConstructSignature -> TsConstructSignature:
    Modifiers<~Yield, ~Await>? 'new' TypeParameters? ParameterList<~Yield, ~Await> TypeAnnotation? ;

# Note: using IdentifierName instead of BindingIdentifier to avoid r/r
# conflicts with ComputedPropertyName.
IndexSignature<WithDeclare, Yield, Await> -> TsIndexSignature:
    [!WithDeclare] Modifiers?
          '[' (IdentifierName<+WithoutKeywords, +WithoutNew> -> NameIdent) ':' Type ']' TypeAnnotationopt
  | [WithDeclare] (Modifiers<+WithoutStatic> | StaticModifiers)?
          '[' (IdentifierName<+WithoutKeywords, +WithoutNew> -> NameIdent) ':' Type ']' TypeAnnotationopt
;

MethodSignature -> TsMethodSignature:
    Modifiers<~Yield, ~Await>? PropertyName<+WithoutNew, ~Yield, ~Await> ('?' -> TsOptional)? FormalParameters<~Yield, ~Await>
  | Modifiers<~Yield, ~Await>? ((('new' -> NameIdent) -> LiteralPropertyName) -> PropertyName) ('?' -> TsOptional) FormalParameters<~Yield, ~Await>
;

AccessorSignature -> TsTypeMember:
    Modifiers<~Yield, ~Await>? 'get' PropertyName<~Yield, ~Await> GetterParameters TypeAnnotationopt  -> Getter
  | Modifiers<~Yield, ~Await>? 'set' PropertyName<~Yield, ~Await> SetterParameters                    -> Setter
;

TypeAliasDeclaration -> TsTypeAliasDecl:
    'type' .afterModifier BindingIdentifier TypeParameters? '=' Type ';' ;

# A.5 Interfaces

InterfaceDeclaration -> TsInterface:
    'interface' .afterModifier BindingIdentifier TypeParametersopt InterfaceExtendsClause? ObjectType ;

InterfaceExtendsClause -> TsInterfaceExtends:
    'extends' (HeritageTypeReference separator ',')+ ;

# A.7 Enums

EnumDeclaration -> TsEnum:
    ('const' -> TsConst)? 'enum' BindingIdentifier EnumBody ;

EnumBody -> TsEnumBody:
    '{' .recoveryScope ((EnumMember separator ',')+ ','?)? '}' ;

EnumMember -> TsEnumMember:
    PropertyName<~Yield, ~Await>
  | PropertyName<~Yield, ~Await> '=' (AssignmentExpression<+In, ~Yield, ~Await> | BrokenExpr)
;

# A.8 Namespaces

NamespaceDeclaration -> TsNamespace:
    ('namespace' | 'module') .afterModifier IdentifierPath NamespaceBody
  | 'module' .afterModifier (StringLiteral -> Literal) ('with' ObjectType)? NamespaceBody  # only ambient modules have quoted names
;

IdentifierPath:
    BindingIdentifier
  | IdentifierPath '.' (IdentifierName -> NameIdent)
;

NamespaceBody -> TsNamespaceBody:
    '{' .recoveryScope ModuleItemList<~Await>? '}' ;

ImportAliasDeclaration -> TsImportAliasDecl:
    'import' (?= !StartOfTypeImport) BindingIdentifier '=' EntityName ';'
  | 'import' (?= StartOfTypeImport) ('type' -> TsTypeOnly) BindingIdentifier '=' EntityName ';'
;

EntityName:
    NamespaceName<+WithoutKeywords, +WithoutNew> ;

# A.10 Ambients

%interface TsAmbientElement, TsAmbientClassElement;

# Decorators of ambient classes come before declare or export, or after export. (The grammar also
# accepts other modifiers there.)
AmbientDeclaration<Yield, Await>:
    'declare' .afterModifier AmbientVariableDeclaration   -> TsAmbientVar
  | 'declare' .afterModifier AmbientFunctionDeclaration   -> TsAmbientFunc
  | Modifiers? 'declare' .afterModifier AmbientClassDeclaration  -> TsAmbientClass
  | 'declare' .afterModifier AmbientInterfaceDeclaration  -> TsAmbientInterface
  | 'declare' .afterModifier AmbientEnumDeclaration       -> TsAmbientEnum
  | 'declare' .afterModifier AmbientNamespaceDeclaration  -> TsAmbientNamespace
  | 'declare' .afterModifier AmbientModuleDeclaration     -> TsAmbientModule
  | 'declare' .afterModifier AmbientGlobalDeclaration     -> TsAmbientGlobal
  | 'declare' .afterModifier TypeAliasDeclaration         -> TsAmbientTypeAlias
;

AmbientVariableDeclaration:
    ('var' -> Var) AmbientBindingList ';'
  | ('let' -> Let) AmbientBindingList ';'
  | ('const' -> Const) AmbientBindingList ';'
  | UsingKeyword AmbientBindingList<+WithoutPattern> ';'
  | AwaitUsingKeyword AmbientBindingList<+WithoutPattern> ';'
;

%flag WithoutPattern = false;

AmbientBindingList<WithoutPattern>:
    AmbientBinding
  | AmbientBindingList ',' AmbientBinding
;

AmbientBinding<WithoutPattern> -> TsAmbientBinding:
    BindingIdentifier TypeAnnotation? Initializer<+In, ~Yield, ~Await>?
  | [!WithoutPattern] BindingPattern<~Yield, ~Await> TypeAnnotation? Initializer<+In, ~Yield, ~Await>?
;

AmbientFunctionDeclaration:
    'function' BindingIdentifier FormalParameters<~Yield, ~Await> ';' ;

AmbientClassDeclaration:
    Modifiers<~Yield, ~Await>? 'class' BindingIdentifier TypeParametersopt ClassTail<~Yield, ~Await> ;

AmbientInterfaceDeclaration:
    Modifiers<~Yield, ~Await>? 'interface' .afterModifier BindingIdentifier TypeParametersopt InterfaceExtendsClause? ObjectType ;

AmbientEnumDeclaration:
    ('const' -> TsConst)? 'enum' BindingIdentifier EnumBody ;

AmbientNamespaceDeclaration:
    'namespace' .afterModifier IdentifierPath AmbientNamespaceBody ;

AmbientGlobalDeclaration:
    'global' ('{' .recoveryScope ModuleBodyopt<~Await> '}' | ';') ;

AmbientNamespaceBody:
    '{' .recoveryScope AmbientNamespaceElement+? '}' ;

AmbientNamespaceElement -> TsAmbientElement /* interface */:
    'export'? AmbientVariableDeclaration   -> TsAmbientVar
  | 'export'? AmbientFunctionDeclaration   -> TsAmbientFunc
  | 'export'? AmbientClassDeclaration      -> TsAmbientClass
  | Modifiers<~Yield, ~Await> 'export' AmbientClassDeclaration  -> TsAmbientClass
  | 'export'? AmbientInterfaceDeclaration  -> TsAmbientInterface
  | 'export'? AmbientEnumDeclaration       -> TsAmbientEnum
  | 'export'? AmbientNamespaceDeclaration  -> TsAmbientNamespace
  | 'export'? AmbientModuleDeclaration     -> TsAmbientModule
  | 'export'? ImportAliasDeclaration       -> TsAmbientImportAlias
  | 'export'? TypeAliasDeclaration         -> TsAmbientTypeAlias
  | 'export' ('type' -> TsTypeOnly)? ExportClause ';'  -> TsAmbientExportDecl
  | EmptyStatement
;

# Modules with quoted names can have import attributes, as a type literal (TS 7).
AmbientModuleDeclaration:
    'module' .afterModifier ((StringLiteral -> Literal) ('with' ObjectType)? | IdentifierPath) (AmbientModuleBody | ';') ;

AmbientModuleBody:
    '{' .recoveryScope AmbientModuleElement+? '}' ;

AmbientModuleElement -> TsAmbientElement /* interface */:
    ImportDeclaration
  | ImportRequireDeclaration
  | 'export'? AmbientVariableDeclaration                                            -> TsAmbientVar
  | 'export'? AmbientFunctionDeclaration                                            -> TsAmbientFunc
  | 'export'? AmbientClassDeclaration                                               -> TsAmbientClass
  | Modifiers<~Yield, ~Await> 'export' AmbientClassDeclaration                      -> TsAmbientClass
  | 'export'? AmbientInterfaceDeclaration                                           -> TsAmbientInterface
  | 'export'? AmbientEnumDeclaration                                                -> TsAmbientEnum
  | 'export'? AmbientNamespaceDeclaration                                           -> TsAmbientNamespace
  | 'export'? AmbientModuleDeclaration                                              -> TsAmbientModule
  | 'export'? ImportAliasDeclaration                                                -> TsAmbientImportAlias
  | 'export'? TypeAliasDeclaration                                                  -> TsAmbientTypeAlias
  | 'export' ('type' -> TsTypeOnly)? ExportClause ';'                               -> TsAmbientExportDecl
  | 'export' ('type' -> TsTypeOnly)? '*' ('as' ModuleExportName)? FromClause (.noLineBreak AssertClause)? ';'  -> ExportDecl
  | 'export' ('type' -> TsTypeOnly)? ExportClause FromClause (.noLineBreak AssertClause)? ';'                 -> ExportDecl
  | 'export' 'default' HoistableDeclaration<+Default>                               -> ExportDefault
  | Modifiers<~Yield, ~Await>? 'export' 'default' ClassDeclaration<~Yield, ~Await, +Default>  -> ExportDefault
  | 'export' 'default' DefaultInterface                                             -> ExportDefault
  | 'export' 'default' AssignmentExpression<+In, ~Yield, ~Await, +NoFuncClass> ';'  -> ExportDefault
  | 'export' '=' AssignmentExpression<+In, ~Yield, ~Await> ';'                      -> TsExportAssignment
  | AmbientGlobalDeclaration                                                        -> TsAmbientGlobal
  | EmptyStatement
;

%%

{{define "onBeforeLexer"}}
type Dialect int

const (
	Javascript Dialect = iota
	Typescript
	TypescriptJsx
)
{{end}}

{{define "stateVars"}}
	Dialect Dialect
	token   token.Type // last token other than a comment
	lastEnd int        // end offset of that token
	Stack   []int // stack of JSX states, non-empty for StateJsx*
{{end}}

{{define "initStateVars"}}
	l.Dialect = Javascript
	l.token = token.UNAVAILABLE
	l.lastEnd = 0
	l.Stack = nil
{{end}}

{{define "onAfterNext"}}
	if tok == token.SINGLELINECOMMENT || tok == token.MULTILINECOMMENT {
		if tok == token.SINGLELINECOMMENT && l.source[l.tokenOffset] == '#' && !l.atStart() {
			// A hashbang comment is only allowed at the start of the input.
			return token.INVALID_TOKEN
		}
		// Comments change neither the state nor the previous token.
		return tok
	}

	// There is an ambiguity in the language that a slash can either represent
	// a division operator, or start a regular expression literal. This gets
	// disambiguated at the grammar level - division always follows an
	// expression, while regex literals are expressions themselves. Here we use
	// some knowledge about the grammar to decide whether the next token can be
	// a regular expression literal.
	//
	// See the following thread for more details:
	// http://stackoverflow.com/questions/5519596/when-parsing-javascript-what

	if l.State <= StateTemplateExprDiv {
		// The lowest bit of "l.State" determines how to interpret a forward
		// slash if it happens to be the next character.
		//   unset: start of a regular expression literal
		//   set:   start of a division operator (/ or /=)
		switch tok {
		case token.NEW, token.DELETE, token.VOID, token.TYPEOF, token.INSTANCEOF,
      token.IN, token.DO, token.RETURN, token.CASE, token.THROW, token.ELSE, token.EXTENDS:

			if l.token == token.DOT || l.token == token.QUESTDOT {
				// A property name, as in "a.delete / 2".
				l.State |= 1
			} else {
				l.State &^= 1
			}
		case token.TEMPLATEHEAD:
			l.State |= 1
			l.pushState(StateTemplate)
		case token.TEMPLATEMIDDLE:
			l.State = StateTemplate
		case token.TEMPLATETAIL:
			l.popState()
		case token.RPAREN, token.RBRACK:
			// TODO support if (...) /aaaa/;
			l.State |= 1
		case token.PLUSPLUS, token.MINUSMINUS:
			if l.lineBreakBefore() {
				// This is a pre-increment/decrement, so we expect a regular expression.
				l.State &^= 1
			}
			// Otherwise: if we were expecting a regular expression literal before this
			// token, this is a pre-increment/decrement, otherwise, this is a post. We
			// can just propagate the previous value of the lowest bit of the state.
		case token.LT:
			if l.State&1 == 0 {
				// Start a new JSX tag.
				switch l.Dialect {
				case TypescriptJsx:
					copy := l.Copy()
					copy.Dialect = Typescript
					nextTok := func() token.Type {
						for {
							t := copy.Next()
							if t != token.SINGLELINECOMMENT && t != token.MULTILINECOMMENT {
								return t
							}
						}
					}
					first := nextTok()
					if first == token.CONST {
						first = nextTok()
					}
					if first == token.IDENTIFIER || (first >= keywordStart && first < keywordEnd) {
						var isArrowFunc bool
						switch nextTok() {
						case token.EXTENDS:
							copy.State |= 1 // tsc scans a slash here, not a regular expression
							fourth := nextTok()
							isArrowFunc = fourth != token.ASSIGN && fourth != token.GT && fourth != token.DIV
						case token.COMMA, token.ASSIGN:
							isArrowFunc = true
						}
						if !isArrowFunc {
							l.State |= 1
							l.pushState(StateJsxTag)
						}
					} else {
						l.State |= 1
						l.pushState(StateJsxTag)
					}
				case Typescript:
					// JSX is not allowed in pure TypeScript.
				default:
					l.State |= 1
					l.pushState(StateJsxTag)
				}
			} else {
				l.State &^= 1
			}
		case token.LBRACE:
			l.State &^= 1
			if l.State >= StateTemplate {
				l.pushState(StateTemplateExpr)
			}
		case token.RBRACE:
			l.State &^= 1
			if l.State >= StateTemplate {
				l.popState()
			}
		case token.EXCL:
			if l.Dialect != Javascript && !l.lineBreakBefore() {
				switch l.token {
				case token.RPAREN, token.RBRACK, token.RBRACE, token.PRIVATEIDENTIFIER,
          token.IDENTIFIER, token.NOSUBSTITUTIONTEMPLATE, token.THIS,
          token.NULL, token.TRUE, token.FALSE, token.STRINGLITERAL,
          token.NUMERICLITERAL:

					// TS non-null assertion.
					l.State |= 1
				case token.NEW, token.DELETE, token.VOID, token.TYPEOF,
          token.INSTANCEOF, token.IN, token.DO, token.RETURN, token.CASE,
          token.THROW, token.ELSE:

					l.State &^= 1
				default:
					if l.token >= keywordStart && l.token < keywordEnd {
						// TS non-null assertion.
						l.State |= 1
					} else {
						// Unary expression.
						l.State &^= 1
					}
				}
			} else {
				l.State &^= 1
			}
		default:
			if tok >= punctuationStart && tok < punctuationEnd {
				l.State &^= 1
			} else {
				l.State |= 1
			}
		}
	} else {
		// Handling JSX states.
		switch tok {
		case token.DIV:
			if l.State == StateJsxTag && l.token == token.LT {
				l.State = StateJsxClosingTag
				if len(l.Stack) > 0 {
					l.Stack = l.Stack[:len(l.Stack)-1]
				}
			}
		case token.GT:
			if l.State == StateJsxTypeArgs || l.State == StateJsxClosingTag || l.token == token.DIV {
				l.popState()
			} else {
				l.State = StateJsxText
			}
		case token.GTGT, token.GTGTGT, token.GTASSIGN, token.GTGTASSIGN, token.GTGTGTASSIGN:
			if l.State == StateJsxTypeArgs {
				// Type arguments close one at a time.
				l.rewind(l.tokenOffset + 1)
				tok = token.GT
				l.popState()
			}
		case token.LTLT:
			if l.State == StateJsxTypeArgs {
				// Types start type arguments or parameters one at a time.
				l.rewind(l.tokenOffset + 1)
				tok = token.LT
				l.pushState(StateJsxTypeArgs)
			}
		case token.TEMPLATEHEAD:
			if l.State == StateJsxTypeArgs {
				// A template literal type.
				l.pushState(StateTemplate)
			}
		case token.LBRACE:
			if l.State != StateJsxTypeArgs {
				l.pushState(StateTemplateExpr)
			}
		case token.LT:
			if l.Dialect == TypescriptJsx && l.State != StateJsxText && l.token != token.ASSIGN {
				// Type arguments.
				l.pushState(StateJsxTypeArgs)
			} else {
				// Start a new JSX tag.
				l.pushState(StateJsxTag)
			}
		}
	}
	l.token = tok
	l.lastEnd = l.offset
{{end}}

{{define "onAfterLexer"}}
func (l *Lexer) pushState(newState int) {
	l.Stack = append(l.Stack, l.State)
	l.State = newState
}

func (l *Lexer) popState() {
	if ln := len(l.Stack); ln > 0 {
		l.State = l.Stack[ln-1]
		l.Stack = l.Stack[:ln-1]
	} else {
		l.State = StateDiv
	}
}
{{end}}

{{define "streamStateVars" -}}
	delayed      symbol // by semicolon insertion and for splitting >> into two tokens
	recoveryMode bool   // forces use of simplified semicolon insertion rules during error recovery
	script       bool   // parsing a script: HTML-like comments are recognized (Annex B)
	colonAt      int    // the start of an expression followed by a colon (see StartOfArrowFunction)
	colonCheck   bool   // the current lookahead started at colonAt
	colonDepths  []int  // the sizes of the parser stack where such expressions start (see beforeColon)

	lastToken   token.Type
	lastEnd     int
	lastLine    int // 1-based, the line where the last token starts
	lastEndLine int // the line where it ends
	laSession   *session // the results of the lookaheads that the stream starts; nil if none yet
{{end}}

{{define "initStreamStateVars" -}}
	s.delayed.symbol = noToken
	s.recoveryMode = false
	s.script = false
	s.colonAt = -1
	s.colonCheck = false
	s.colonDepths = s.colonDepths[:0]
	s.lastToken = token.UNAVAILABLE
	s.lastEnd = 0
	s.lastLine = 1
	s.lastEndLine = 1
	s.laSession = nil
{{end}}

{{define "onLookaheadKey" -}}
	// At the start of an expression followed by a colon, arrow functions are recognized by another
	// rule (see StartOfArrowFunction).
	stream.colonCheck = next.offset == stream.colonAt
	stream.colonDepths = nil
	if stream.colonCheck {
		key |= 1 << 63
	}
{{end}}

{{define "onAfterLookahead" -}}
	// Keep the results of the lookaheads that the stream started in this one.
	ts.laSession = stream.laSession
{{end}}

{{define "onAfterStream" -}}
func (s *TokenStream) SetDialect(d Dialect) {
	s.lexer.Dialect = d
}
{{end}}

{{define "onAfterParser" -}}
{{range $index, $inp := .Parser.Inputs -}}
{{if and (not $inp.Synthetic) (eq ($.NontermID $inp.Nonterm) "Script") -}}
const scriptStartState = {{$index}}
{{end -}}
{{end -}}
{{end}}

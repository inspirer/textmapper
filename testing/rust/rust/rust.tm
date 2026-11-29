# Rust grammar.
#
# This is parsers/rust/rust.tm with semantic actions in Rust: the grammar rules are the same,
# and so are the trees. See parsers/rust for the tests and SPEC.md, which explains the
# decisions taken here.
#
# Token names follow the syntax kinds of rust-analyzer, so that trees produced by this parser
# can be compared with rust-analyzer's node by node.

language rust(rust);

eventBased = true
fileNode = "SourceFile"
optimizeTables = true
tokenStream = true
fixWhitespace = true
customImpl = ["streamNext", "streamLine", "streamReportIgnored", "skipBrokenCode", "recoverFromError"]

:: lexer

# The lexer starts in "start", where a shebang line and a frontmatter block are recognized,
# and switches to "initial" after the first token. "suffix" scans literal suffixes for
# literals that are completed by hand-written code (raw strings).
%s initial, start;
%x suffix;

<*> eoi: /{eoi}/

invalid_token:
error:

# Tokens produced by the token stream rather than the lexer:
#   - TURBOFISH: `::` in front of `<`, `<<` or `(` (distinguished by one token of lookahead);
#   - FORCED_*_KW: forced weak keywords (`k#union`, `k#raw`...), valid only in keyword positions;
#   - LIFETIME_KW: `'static` and `'_`, valid as lifetimes but not as labels;
#   - SUFFIXED_INT / SUFFIXED_STRING: integer and string literals that carry a suffix.
TURBOFISH:
FORCED_AUTO_KW:
FORCED_BIKESHED_KW:
FORCED_DEFAULT_KW:
FORCED_MACRO_RULES_KW:
FORCED_RAW_KW:
FORCED_SAFE_KW:
FORCED_UNION_KW:
FORCED_YEET_KW:
LIFETIME_KW:
SUFFIXED_INT:
SUFFIXED_STRING:

# Pseudo-tokens for precedence resolution in the grammar.
resolveShift:

# Whitespace is Pattern_White_Space. Only two of these characters are not ASCII control
# characters or spaces: the left-to-right and right-to-left marks.
ws = /[\t\n\v\f\r \x{85}\x{200e}\x{200f}\x{2028}\x{2029}]/

WHITESPACE: /{ws}+/  (space)

<start> {
  # A shebang line can only appear at the very beginning of a file and must not look like an
  # inner attribute (#![...]). The token includes the line break.
  SHEBANG: /#!/                           { tok = self.shebang(); }

  # A frontmatter block (as used by single-file Cargo scripts) follows the shebang, if any,
  # and blank lines. It is fenced by lines of three or more dashes; the token covers the blank
  # lines before it and the line break after the closing fence. The opening fence can be
  # followed by an info string, an identifier that can also contain `-` and `.`. The rule
  # matches the blank lines and the opening line, and frontmatter finds the rest.
  FRONTMATTER: /({ws}*\n)?-{3,}[ \t]*({idStart}({idContinue}|-|\.)*)?[ \t]*\r?\n/
                                          { tok = self.frontmatter(&mut space); }
}

# Comments. Doc comments are real tokens: they turn into attributes and may only appear where
# attributes can. Line comments with exactly three slashes are outer doc comments, `//!`
# starts an inner one.
COMMENT: /\/\/([^\/!\n][^\n]*)?/
COMMENT: /\/\/\/\/[^\n]*/
OUTER_DOC_COMMENT: /\/\/\/([^\/\n][^\n]*)?/      { tok = self.doc_comment(tok); }
INNER_DOC_COMMENT: /\/\/![^\n]*/                 { tok = self.doc_comment(tok); }

# Block comments nest, which is beyond regular expressions: the rule matches the opening
# delimiter and blockComment consumes the rest. `/**` and `/*!` start doc comments, except
# for `/**/` and `/***...`.
COMMENT: /\/\*/                                  { tok = self.block_comment(); }

# Identifiers and keywords.
#
# Identifiers start with XID_Start or an underscore and continue with XID_Continue, as
# defined by Unicode 18.0.0 (see idStartNonAscii and idContinueNonAscii at the end of this
# section).

idStart = /[a-zA-Z_]|{idStartNonAscii}/
idContinue = /[a-zA-Z0-9_]|{idContinueNonAscii}/

IDENT: /{idStart}{idContinue}*/  (class)

# Raw identifiers allow using keywords as names. `r#_`, `r#crate`, `r#self`, `r#super` and
# `r#Self` are errors.
IDENT: /r#{idStart}{idContinue}*/                { tok = self.raw_ident(); }

# A forced keyword (k#name) is reserved syntax since the 2021 edition. Earlier editions
# see an identifier `k` followed by `#`.
IDENT: /k#{idStart}{idContinue}*/                { tok = self.forced_keyword(); }

'_' (UNDERSCORE): /_/

# Strict keywords.
'Self' (SELF_TYPE_KW): /Self/
'abstract' (ABSTRACT_KW): /abstract/
'as' (AS_KW): /as/
'become' (BECOME_KW): /become/
'box' (BOX_KW): /box/
'break' (BREAK_KW): /break/
'const' (CONST_KW): /const/
'continue' (CONTINUE_KW): /continue/
'crate' (CRATE_KW): /crate/
'do' (DO_KW): /do/
'else' (ELSE_KW): /else/
'enum' (ENUM_KW): /enum/
'extern' (EXTERN_KW): /extern/
'false' (FALSE_KW): /false/
'final' (FINAL_KW): /final/
'fn' (FN_KW): /fn/
'for' (FOR_KW): /for/
'if' (IF_KW): /if/
'impl' (IMPL_KW): /impl/
'in' (IN_KW): /in/
'let' (LET_KW): /let/
'loop' (LOOP_KW): /loop/
'macro' (MACRO_KW): /macro/
'match' (MATCH_KW): /match/
'mod' (MOD_KW): /mod/
'move' (MOVE_KW): /move/
'mut' (MUT_KW): /mut/
'override' (OVERRIDE_KW): /override/
'priv' (PRIV_KW): /priv/
'pub' (PUB_KW): /pub/
'ref' (REF_KW): /ref/
'return' (RETURN_KW): /return/
'self' (SELF_KW): /self/
'static' (STATIC_KW): /static/
'struct' (STRUCT_KW): /struct/
'super' (SUPER_KW): /super/
'trait' (TRAIT_KW): /trait/
'true' (TRUE_KW): /true/
'type' (TYPE_KW): /type/
'typeof' (TYPEOF_KW): /typeof/
'unsafe' (UNSAFE_KW): /unsafe/
'unsized' (UNSIZED_KW): /unsized/
'use' (USE_KW): /use/
'virtual' (VIRTUAL_KW): /virtual/
'where' (WHERE_KW): /where/
'while' (WHILE_KW): /while/
'yield' (YIELD_KW): /yield/

# Keywords since the 2018 edition (identifiers before).
'async' (ASYNC_KW): /async/
'await' (AWAIT_KW): /await/
'dyn' (DYN_KW): /dyn/
'try' (TRY_KW): /try/

# Keywords since the 2024 edition (identifiers before).
'gen' (GEN_KW): /gen/

# Weak (contextual) keywords: they have a special meaning in certain positions only and
# are identifiers everywhere else.
'auto' (AUTO_KW): /auto/
'bikeshed' (BIKESHED_KW): /bikeshed/
'default' (DEFAULT_KW): /default/
'macro_rules' (MACRO_RULES_KW): /macro_rules/
'pin' (PIN_KW): /pin/
'raw' (RAW_KW): /raw/
'reuse' (REUSE_KW): /reuse/
'safe' (SAFE_KW): /safe/
'union' (UNION_KW): /union/
'yeet' (YEET_KW): /yeet/

# Keywords that only exist in the forced form (k#name). They introduce built-in syntax
# that has no surface form of its own, such as `k#offset_of(Type, field)`.
CATCH_KW:
CONTRACT_ENSURES_KW:
CONTRACT_REQUIRES_KW:
DEREF_KW:
FIELD_OF_KW:
OFFSET_OF_KW:
PATTERN_TYPE_KW:
TYPE_ASCRIBE_KW:
UNWRAP_BINDER_KW:
VIEW_TYPE_KW:
WRAP_BINDER_KW:

# Lifetimes and labels.

LIFETIME_IDENT: /'{idStart}{idContinue}*/
LIFETIME_IDENT: /'r#{idStart}{idContinue}*/      { tok = self.raw_lifetime(); }
invalid_token: /'[0-9]{idContinue}*/

# Character and byte literals.
#
# A quote followed by an identifier is a lifetime unless another quote closes it, so `'ab'`
# is a (malformed) character literal while `'ab+'` is a lifetime followed by `+` and an
# unterminated literal. When the quote is not followed by an identifier character, the
# literal extends to the closing quote, but stops early before a slash, at the end of a line
# or at the end of input. Literals can carry a suffix, which is an identifier, except for
# the malformed ones that look like a lifetime (`'ab'cd` ends after the second quote).

suffix = /{idStart}{idContinue}*/

# The first character of a literal that does not start like a lifetime: ASCII punctuation,
# whitespace or a control character, or an escape. (Other characters only form
# single-character literals.)
charFirst = /[\x00-\x09\x0b-\x26\x28-\x2e\x3a-\x40\x5b\x5d-\x5e\x60\x7b-\x7f]|\\(.|\n)/
charRest = /[^'\/\n\\]|\\(.|\n)/

CHAR: /'[^\\]'{suffix}?/                         { tok = self.quoted(tok); }
CHAR: /'({idStart}|[0-9]){idContinue}*'/        { tok = self.quoted(tok); }
CHAR: /'{charFirst}{charRest}*\n?'{suffix}?/     { tok = self.quoted(tok); }
invalid_token: /''{suffix}?/
invalid_token: /'({charFirst}{charRest}*)?\\?/

BYTE: /b'[^\\]'{suffix}?/                        { tok = self.quoted(tok); }
BYTE: /b'{charRest}*\n?'{suffix}?/               { tok = self.quoted(tok); }
invalid_token: /b'{charRest}*\\?/

# String literals. Only `\\` and `\"` matter for finding the end of a string; the
# remaining escapes are validated once the boundaries are known.

strChar = /[^"\\]|\\(.|\n)/

STRING: /"{strChar}*"{suffix}?/                  { tok = self.quoted(tok); }
BYTE_STRING: /b"{strChar}*"{suffix}?/            { tok = self.quoted(tok); }
C_STRING: /c"{strChar}*"{suffix}?/               { tok = self.quoted(tok); }
invalid_token: /[bc]?"{strChar}*\\?/

# Raw strings end with a quote followed by as many hashes as they started with, which is
# beyond regular expressions: the rules match the opening delimiter and rawString finds the
# end. A malformed opening delimiter (`r#` followed by neither a quote nor an identifier)
# consumes one more character; its low priority lets raw identifiers and well-formed
# openings of the same length win. Before 2021, `cr` is an identifier in front of `#`.

STRING: /r#*"/                                   { tok = self.raw_string(tok); }
BYTE_STRING: /br#*"/                             { tok = self.raw_string(tok); }
C_STRING: /cr#*"/                                { tok = self.raw_string(tok); }
invalid_token: /[bc]?r#+(.|\n)?/  -1            { tok = self.malformed_raw_string(); }

# Numbers.
#
# Integers are decimal, binary (0b), octal (0o) or hexadecimal (0x), with underscores
# allowed between and after the digits. A dot followed by digits, or by anything other
# than another dot or an identifier, makes a decimal number a float (`1.` and `1.0` are
# floats, `1..2` and `1.foo()` start with an integer). A float can also have an exponent.
#
# Literals that start like a number but are malformed (no digits after a base prefix,
# binary or octal digits out of range, floats with a base prefix, exponents without digits)
# form single invalid tokens. They take priority over valid interpretations of the same
# text, which in turn prefer floats over integers with a suffix (`1e3` is a float, not 1
# with the suffix `e3`). Underscores right after a base prefix or an exponent are digit
# separators, so the suffix of `0x` or of an empty exponent cannot start with one.

dec = /[0-9][0-9_]*/
exp = /[eE][+-]?_*[0-9][0-9_]*/
badExp = /[eE][+-]?_*/
frac = /[0-9][0-9_]*({exp}|{badExp})?/
letterSuffix = /([a-zA-Z]|{idStartNonAscii}){idContinue}*/
hexSuffix = /([g-zG-Z]|{idStartNonAscii}){idContinue}*/

INT_NUMBER: /{dec}{suffix}?/
INT_NUMBER: /0b_*[01][01_]*{suffix}?/
INT_NUMBER: /0o_*[0-7][0-7_]*{suffix}?/
INT_NUMBER: /0x_*[0-9a-fA-F][0-9a-fA-F_]*{suffix}?/

FLOAT_NUMBER: /{dec}\./  1
FLOAT_NUMBER: /{dec}\.[0-9][0-9_]*({exp})?{suffix}?/  1
FLOAT_NUMBER: /{dec}{exp}{suffix}?/  1

# An integer followed by `..` or by `.` and an identifier is just the integer.
INT_NUMBER: /({dec}|0[bo][0-9_]*|0x[0-9a-fA-F_]*)\.(\.|{idStart})/   { tok = self.int_before_dot(); }

invalid_token: /0[bo]_*{letterSuffix}?/  2
invalid_token: /0x_*{hexSuffix}?/  2
invalid_token: /0b[0-9_]*[2-9][0-9_]*{suffix}?/  2
invalid_token: /0o[0-9_]*[89][0-9_]*{suffix}?/  2
invalid_token: /0[bo][0-9_]*[0-9][0-9_]*(\.({frac}{suffix}?)?|{exp}{suffix}?|{badExp}{letterSuffix}?)/  2
invalid_token: /0x[0-9a-fA-F_]*[0-9a-fA-F][0-9a-fA-F_]*\.({frac}{suffix}?)?/  2
invalid_token: /{dec}(\.[0-9][0-9_]*)?{badExp}{letterSuffix}?/  2

# Punctuation. Multi-character operators are formed greedily; the parser splits them back
# into single characters where an operator cannot appear (e.g. `>>` closing two generic
# argument lists, or `&&` in front of an expression).

';' (SEMICOLON): /;/
',' (COMMA): /,/
'(' (L_PAREN): /\(/
')' (R_PAREN): /\)/
'{' (L_CURLY): /\{/
'}' (R_CURLY): /\}/
'[' (L_BRACK): /\[/
']' (R_BRACK): /\]/
'<' (L_ANGLE): /</
'>' (R_ANGLE): />/
'@' (AT): /@/
'#' (POUND): /#/
'~' (TILDE): /~/
'?' (QUESTION): /\?/
'$' (DOLLAR): /\$/
'&' (AMP): /&/
'|' (PIPE): /\|/
'+' (PLUS): /\+/
'*' (STAR): /\*/
'/' (SLASH): /\//
'^' (CARET): /\^/
'%' (PERCENT): /%/
'.' (DOT): /\./
'..' (DOT2): /\.\./
'...' (DOT3): /\.\.\./
'..=' (DOT2EQ): /\.\.=/
':' (COLON): /:/
'::' (COLON2): /::/
'=' (EQ): /=/
'==' (EQ2): /==/
'=>' (FAT_ARROW): /=>/
'!' (BANG): /!/
'!=' (NEQ): /!=/
'-' (MINUS): /-/
'->' (THIN_ARROW): /->/
'<=' (LTEQ): /<=/
'>=' (GTEQ): />=/
'+=' (PLUSEQ): /\+=/
'-=' (MINUSEQ): /-=/
'|=' (PIPEEQ): /\|=/
'&=' (AMPEQ): /&=/
'^=' (CARETEQ): /\^=/
'/=' (SLASHEQ): /\/=/
'*=' (STAREQ): /\*=/
'%=' (PERCENTEQ): /%=/
'&&' (AMP2): /&&/
'||' (PIPE2): /\|\|/
'<<' (SHL): /<</
'>>' (SHR): />>/
'<<=' (SHLEQ): /<<=/
'>>=' (SHREQ): />>=/

# `#"` and `##` are reserved since the 2024 edition (for guarded strings). Earlier editions
# see a `#` followed by whatever comes next.
invalid_token: /#["#]/                           { tok = self.reserved_pound(); }

<suffix> {
  IDENT: /{idStart}{idContinue}*/
}

# Non-ASCII characters of XID_Start and XID_Continue (Unicode 18.0.0), generated from
# DerivedCoreProperties.txt.
idStartNonAscii = /[\u{aa}\u{b5}\u{ba}\u{c0}-\u{d6}\u{d8}-\u{f6}\u{f8}-\u{2c1}\u{2c6}-\u{2d1}\u{2e0}-\u{2e4}\u{2ec}\u{2ee}\u{370}-\u{374}\u{376}-\u{377}\u{37b}-\u{37d}\u{37f}\u{386}\u{388}-\u{38a}\u{38c}\u{38e}-\u{3a1}\u{3a3}-\u{3f5}\u{3f7}-\u{481}\u{48a}-\u{52f}\u{531}-\u{556}\u{558}-\u{559}\u{560}-\u{588}\u{58b}-\u{58c}\u{5d0}-\u{5ea}\u{5ef}-\u{5f2}\u{620}-\u{64a}\u{66e}-\u{66f}\u{671}-\u{6d3}\u{6d5}\u{6e5}-\u{6e6}\u{6ee}-\u{6ef}\u{6fa}-\u{6fc}\u{6ff}\u{710}\u{712}-\u{72f}\u{74d}-\u{7a5}\u{7b1}\u{7ca}-\u{7ea}\u{7f4}-\u{7f5}\u{7fa}\u{800}-\u{815}\u{81a}\u{824}\u{828}\u{840}-\u{858}\u{860}-\u{86a}\u{870}-\u{887}\u{889}-\u{88f}\u{8a0}-\u{8c9}\u{904}-\u{939}\u{93d}\u{950}\u{958}-\u{961}\u{971}-\u{980}\u{985}-\u{98c}\u{98f}-\u{990}\u{993}-\u{9a8}\u{9aa}-\u{9b0}\u{9b2}\u{9b6}-\u{9b9}\u{9bd}\u{9ce}\u{9dc}-\u{9dd}\u{9df}-\u{9e1}\u{9f0}-\u{9f1}\u{9fc}\u{a05}-\u{a0a}\u{a0f}-\u{a10}\u{a13}-\u{a28}\u{a2a}-\u{a30}\u{a32}-\u{a33}\u{a35}-\u{a36}\u{a38}-\u{a39}\u{a59}-\u{a5c}\u{a5e}\u{a72}-\u{a74}\u{a85}-\u{a8d}\u{a8f}-\u{a91}\u{a93}-\u{aa8}\u{aaa}-\u{ab0}\u{ab2}-\u{ab3}\u{ab5}-\u{ab9}\u{abd}\u{ad0}\u{ae0}-\u{ae1}\u{af9}\u{b05}-\u{b0c}\u{b0f}-\u{b10}\u{b13}-\u{b28}\u{b2a}-\u{b30}\u{b32}-\u{b33}\u{b35}-\u{b39}\u{b3d}\u{b5c}-\u{b5d}\u{b5f}-\u{b61}\u{b71}\u{b83}\u{b85}-\u{b8a}\u{b8e}-\u{b90}\u{b92}-\u{b95}\u{b99}-\u{b9a}\u{b9c}\u{b9e}-\u{b9f}\u{ba3}-\u{ba4}\u{ba8}-\u{baa}\u{bae}-\u{bb9}\u{bd0}\u{c05}-\u{c0c}\u{c0e}-\u{c10}\u{c12}-\u{c28}\u{c2a}-\u{c39}\u{c3d}\u{c58}-\u{c5a}\u{c5c}-\u{c5d}\u{c60}-\u{c61}\u{c80}\u{c85}-\u{c8c}\u{c8e}-\u{c90}\u{c92}-\u{ca8}\u{caa}-\u{cb3}\u{cb5}-\u{cb9}\u{cbd}\u{cdc}-\u{cde}\u{ce0}-\u{ce1}\u{cf1}-\u{cf2}\u{d04}-\u{d0c}\u{d0e}-\u{d10}\u{d12}-\u{d3a}\u{d3d}\u{d4e}\u{d54}-\u{d56}\u{d5f}-\u{d61}\u{d7a}-\u{d7f}\u{d85}-\u{d96}\u{d9a}-\u{db1}\u{db3}-\u{dbb}\u{dbd}\u{dc0}-\u{dc6}\u{e01}-\u{e30}\u{e32}\u{e40}-\u{e46}\u{e81}-\u{e82}\u{e84}\u{e86}-\u{e8a}\u{e8c}-\u{ea3}\u{ea5}\u{ea7}-\u{eb0}\u{eb2}\u{ebd}\u{ec0}-\u{ec4}\u{ec6}\u{edc}-\u{edf}\u{f00}\u{f40}-\u{f47}\u{f49}-\u{f6c}\u{f88}-\u{f8c}\u{1000}-\u{102a}\u{103f}\u{1050}-\u{1055}\u{105a}-\u{105d}\u{1061}\u{1065}-\u{1066}\u{106e}-\u{1070}\u{1075}-\u{1081}\u{108e}\u{10a0}-\u{10c5}\u{10c7}\u{10cd}\u{10d0}-\u{10fa}\u{10fc}-\u{1248}\u{124a}-\u{124d}\u{1250}-\u{1256}\u{1258}\u{125a}-\u{125d}\u{1260}-\u{1288}\u{128a}-\u{128d}\u{1290}-\u{12b0}\u{12b2}-\u{12b5}\u{12b8}-\u{12be}\u{12c0}\u{12c2}-\u{12c5}\u{12c8}-\u{12d6}\u{12d8}-\u{1310}\u{1312}-\u{1315}\u{1318}-\u{135a}\u{1380}-\u{138f}\u{13a0}-\u{13f5}\u{13f8}-\u{13fd}\u{1401}-\u{166c}\u{166f}-\u{167f}\u{1681}-\u{169a}\u{16a0}-\u{16ea}\u{16ee}-\u{16f8}\u{1700}-\u{1711}\u{171f}-\u{1731}\u{1740}-\u{1751}\u{1760}-\u{176c}\u{176e}-\u{1770}\u{1780}-\u{17b3}\u{17d7}\u{17dc}\u{1820}-\u{1878}\u{1880}-\u{18a8}\u{18aa}\u{18b0}-\u{18f5}\u{1900}-\u{191e}\u{1950}-\u{196d}\u{1970}-\u{1974}\u{1980}-\u{19ab}\u{19b0}-\u{19c9}\u{1a00}-\u{1a16}\u{1a20}-\u{1a54}\u{1aa7}\u{1b05}-\u{1b33}\u{1b45}-\u{1b4c}\u{1b83}-\u{1ba0}\u{1bae}-\u{1baf}\u{1bba}-\u{1be5}\u{1c00}-\u{1c23}\u{1c4d}-\u{1c4f}\u{1c5a}-\u{1c7d}\u{1c80}-\u{1c8a}\u{1c90}-\u{1cba}\u{1cbd}-\u{1cbf}\u{1ce9}-\u{1cec}\u{1cee}-\u{1cf3}\u{1cf5}-\u{1cf6}\u{1cfa}\u{1d00}-\u{1dbf}\u{1e00}-\u{1f15}\u{1f18}-\u{1f1d}\u{1f20}-\u{1f45}\u{1f48}-\u{1f4d}\u{1f50}-\u{1f57}\u{1f59}\u{1f5b}\u{1f5d}\u{1f5f}-\u{1f7d}\u{1f80}-\u{1fb4}\u{1fb6}-\u{1fbc}\u{1fbe}\u{1fc2}-\u{1fc4}\u{1fc6}-\u{1fcc}\u{1fd0}-\u{1fd3}\u{1fd6}-\u{1fdb}\u{1fe0}-\u{1fec}\u{1ff2}-\u{1ff4}\u{1ff6}-\u{1ffc}\u{2071}\u{207f}\u{208f}-\u{209f}\u{2102}\u{2107}\u{210a}-\u{2113}\u{2115}\u{2118}-\u{211d}\u{2124}\u{2126}\u{2128}\u{212a}-\u{2139}\u{213c}-\u{213f}\u{2145}-\u{2149}\u{214e}\u{2160}-\u{2188}\u{2c00}-\u{2ce4}\u{2ceb}-\u{2cee}\u{2cf2}-\u{2cf3}\u{2d00}-\u{2d25}\u{2d27}\u{2d2d}\u{2d30}-\u{2d67}\u{2d6f}\u{2d80}-\u{2d96}\u{2da0}-\u{2da6}\u{2da8}-\u{2dae}\u{2db0}-\u{2db6}\u{2db8}-\u{2dbe}\u{2dc0}-\u{2dc6}\u{2dc8}-\u{2dce}\u{2dd0}-\u{2dd6}\u{2dd8}-\u{2dde}\u{3005}-\u{3007}\u{3021}-\u{3029}\u{3031}-\u{3035}\u{3038}-\u{303c}\u{3041}-\u{3096}\u{309d}-\u{309f}\u{30a1}-\u{30fa}\u{30fc}-\u{30ff}\u{3105}-\u{312f}\u{3131}-\u{318e}\u{31a0}-\u{31bf}\u{31f0}-\u{31ff}\u{3400}-\u{4dbf}\u{4e00}-\u{a48c}\u{a4d0}-\u{a4fd}\u{a500}-\u{a60c}\u{a610}-\u{a61f}\u{a62a}-\u{a62b}\u{a640}-\u{a66e}\u{a67f}-\u{a69d}\u{a6a0}-\u{a6ef}\u{a717}-\u{a71f}\u{a722}-\u{a788}\u{a78b}-\u{a7dd}\u{a7e2}\u{a7f1}-\u{a801}\u{a803}-\u{a805}\u{a807}-\u{a80a}\u{a80c}-\u{a822}\u{a840}-\u{a873}\u{a882}-\u{a8b3}\u{a8f2}-\u{a8f7}\u{a8fb}\u{a8fd}-\u{a8fe}\u{a90a}-\u{a925}\u{a930}-\u{a946}\u{a960}-\u{a97c}\u{a984}-\u{a9b2}\u{a9cf}\u{a9e0}-\u{a9e4}\u{a9e6}-\u{a9ef}\u{a9fa}-\u{a9fe}\u{aa00}-\u{aa28}\u{aa40}-\u{aa42}\u{aa44}-\u{aa4b}\u{aa60}-\u{aa76}\u{aa7a}\u{aa7e}-\u{aaaf}\u{aab1}\u{aab5}-\u{aab6}\u{aab9}-\u{aabd}\u{aac0}\u{aac2}\u{aadb}-\u{aadd}\u{aae0}-\u{aaea}\u{aaf2}-\u{aaf4}\u{ab01}-\u{ab06}\u{ab09}-\u{ab0e}\u{ab11}-\u{ab16}\u{ab20}-\u{ab26}\u{ab28}-\u{ab2e}\u{ab30}-\u{ab5a}\u{ab5c}-\u{ab69}\u{ab6c}-\u{ab6d}\u{ab70}-\u{abe2}\u{ac00}-\u{d7a3}\u{d7b0}-\u{d7c6}\u{d7cb}-\u{d7fb}\u{f900}-\u{fa6d}\u{fa70}-\u{fad9}\u{fb00}-\u{fb06}\u{fb13}-\u{fb17}\u{fb1d}\u{fb1f}-\u{fb28}\u{fb2a}-\u{fb36}\u{fb38}-\u{fb3c}\u{fb3e}\u{fb40}-\u{fb41}\u{fb43}-\u{fb44}\u{fb46}-\u{fbb1}\u{fbd3}-\u{fc5d}\u{fc64}-\u{fd3d}\u{fd50}-\u{fd8f}\u{fd92}-\u{fdc7}\u{fdf0}-\u{fdf9}\u{fe71}\u{fe73}\u{fe77}\u{fe79}\u{fe7b}\u{fe7d}\u{fe7f}-\u{fefc}\u{ff21}-\u{ff3a}\u{ff41}-\u{ff5a}\u{ff66}-\u{ff9d}\u{ffa0}-\u{ffbe}\u{ffc2}-\u{ffc7}\u{ffca}-\u{ffcf}\u{ffd2}-\u{ffd7}\u{ffda}-\u{ffdc}\u{10000}-\u{1000b}\u{1000d}-\u{10026}\u{10028}-\u{1003a}\u{1003c}-\u{1003d}\u{1003f}-\u{1004d}\u{10050}-\u{1005d}\u{10080}-\u{100fa}\u{10140}-\u{10174}\u{10280}-\u{1029c}\u{102a0}-\u{102d0}\u{10300}-\u{1031f}\u{1032d}-\u{1034a}\u{10350}-\u{10375}\u{10380}-\u{1039d}\u{103a0}-\u{103c3}\u{103c8}-\u{103cf}\u{103d1}-\u{103d5}\u{10400}-\u{1049d}\u{104b0}-\u{104d3}\u{104d8}-\u{104fb}\u{10500}-\u{10527}\u{10530}-\u{10563}\u{10570}-\u{1057a}\u{1057c}-\u{1058a}\u{1058c}-\u{10592}\u{10594}-\u{10595}\u{10597}-\u{105a1}\u{105a3}-\u{105b1}\u{105b3}-\u{105b9}\u{105bb}-\u{105bc}\u{105c0}-\u{105f3}\u{10600}-\u{10736}\u{10740}-\u{10755}\u{10760}-\u{10767}\u{10780}-\u{10785}\u{10787}-\u{107b0}\u{107b2}-\u{107bf}\u{10800}-\u{10805}\u{10808}\u{1080a}-\u{10835}\u{10837}-\u{10838}\u{1083c}\u{1083f}-\u{10855}\u{10860}-\u{10876}\u{10880}-\u{1089e}\u{108e0}-\u{108f2}\u{108f4}-\u{108f5}\u{10900}-\u{10915}\u{10920}-\u{10939}\u{10940}-\u{10959}\u{10980}-\u{109b7}\u{109be}-\u{109bf}\u{10a00}\u{10a10}-\u{10a13}\u{10a15}-\u{10a17}\u{10a19}-\u{10a35}\u{10a60}-\u{10a7c}\u{10a80}-\u{10a9c}\u{10ac0}-\u{10ac7}\u{10ac9}-\u{10ae4}\u{10b00}-\u{10b35}\u{10b40}-\u{10b55}\u{10b60}-\u{10b72}\u{10b80}-\u{10b91}\u{10c00}-\u{10c48}\u{10c80}-\u{10cb2}\u{10cc0}-\u{10cf2}\u{10d00}-\u{10d23}\u{10d4a}-\u{10d65}\u{10d6f}-\u{10d85}\u{10e80}-\u{10ea9}\u{10eb0}-\u{10eb1}\u{10ec2}-\u{10ec7}\u{10ed9}-\u{10eee}\u{10f00}-\u{10f1c}\u{10f27}\u{10f30}-\u{10f45}\u{10f70}-\u{10f81}\u{10fb0}-\u{10fc4}\u{10fe0}-\u{10ff6}\u{11003}-\u{11037}\u{11071}-\u{11072}\u{11075}\u{11083}-\u{110af}\u{110d0}-\u{110e8}\u{11103}-\u{11126}\u{11144}\u{11147}\u{11150}-\u{11172}\u{11176}\u{11183}-\u{111b2}\u{111c1}-\u{111c4}\u{111da}\u{111dc}\u{11200}-\u{11211}\u{11213}-\u{1122b}\u{1123f}-\u{11240}\u{11280}-\u{11286}\u{11288}\u{1128a}-\u{1128d}\u{1128f}-\u{1129d}\u{1129f}-\u{112a8}\u{112b0}-\u{112de}\u{11305}-\u{1130c}\u{1130f}-\u{11310}\u{11313}-\u{11328}\u{1132a}-\u{11330}\u{11332}-\u{11333}\u{11335}-\u{11339}\u{1133d}\u{11350}\u{1135d}-\u{11361}\u{11380}-\u{11389}\u{1138b}\u{1138e}\u{11390}-\u{113b5}\u{113b7}\u{113d1}\u{113d3}\u{11400}-\u{11434}\u{11447}-\u{1144a}\u{1145f}-\u{11461}\u{11480}-\u{114af}\u{114c4}-\u{114c5}\u{114c7}\u{11580}-\u{115ae}\u{115d8}-\u{115db}\u{11600}-\u{1162f}\u{11644}\u{11680}-\u{116aa}\u{116b8}\u{11700}-\u{1171a}\u{11740}-\u{11746}\u{11800}-\u{1182b}\u{118a0}-\u{118df}\u{118ff}-\u{11906}\u{11909}\u{1190c}-\u{11913}\u{11915}-\u{11916}\u{11918}-\u{1192f}\u{1193f}\u{11941}\u{119a0}-\u{119a7}\u{119aa}-\u{119d0}\u{119e1}\u{119e3}\u{11a00}\u{11a0b}-\u{11a32}\u{11a3a}\u{11a50}\u{11a5c}-\u{11a89}\u{11a9d}\u{11ab0}-\u{11af8}\u{11b0a}\u{11bc0}-\u{11be0}\u{11c00}-\u{11c08}\u{11c0a}-\u{11c2e}\u{11c40}\u{11c72}-\u{11c8f}\u{11d00}-\u{11d06}\u{11d08}-\u{11d09}\u{11d0b}-\u{11d30}\u{11d46}\u{11d60}-\u{11d65}\u{11d67}-\u{11d68}\u{11d6a}-\u{11d89}\u{11d98}\u{11db0}-\u{11ddb}\u{11df1}\u{11ee0}-\u{11ef2}\u{11f02}\u{11f04}-\u{11f10}\u{11f12}-\u{11f33}\u{11fb0}\u{12000}-\u{12399}\u{12400}-\u{1246f}\u{12475}-\u{12543}\u{12550}-\u{12686}\u{12f90}-\u{12ff0}\u{13000}-\u{1342f}\u{13441}-\u{13446}\u{13460}-\u{143fa}\u{14400}-\u{14646}\u{16100}-\u{1611d}\u{16800}-\u{16a38}\u{16a40}-\u{16a5e}\u{16a70}-\u{16abe}\u{16ad0}-\u{16aed}\u{16b00}-\u{16b2f}\u{16b40}-\u{16b43}\u{16b63}-\u{16b77}\u{16b7d}-\u{16b8f}\u{16d40}-\u{16d6c}\u{16e40}-\u{16e7f}\u{16ea0}-\u{16eb8}\u{16ebb}-\u{16ed3}\u{16f00}-\u{16f4a}\u{16f50}\u{16f93}-\u{16f9f}\u{16fe0}-\u{16fe1}\u{16fe3}\u{16ff2}-\u{16ff6}\u{17000}-\u{18cda}\u{18cff}-\u{18d20}\u{18d80}-\u{18df2}\u{18e00}-\u{19191}\u{191a0}-\u{191d2}\u{1aff0}-\u{1aff3}\u{1aff5}-\u{1affb}\u{1affd}-\u{1affe}\u{1b000}-\u{1b128}\u{1b132}\u{1b150}-\u{1b152}\u{1b155}\u{1b164}-\u{1b168}\u{1b170}-\u{1b2fb}\u{1bc00}-\u{1bc6a}\u{1bc70}-\u{1bc7c}\u{1bc80}-\u{1bc88}\u{1bc90}-\u{1bc99}\u{1d400}-\u{1d454}\u{1d456}-\u{1d49c}\u{1d49e}-\u{1d49f}\u{1d4a2}\u{1d4a5}-\u{1d4a6}\u{1d4a9}-\u{1d4ac}\u{1d4ae}-\u{1d4b9}\u{1d4bb}\u{1d4bd}-\u{1d4c3}\u{1d4c5}-\u{1d505}\u{1d507}-\u{1d50a}\u{1d50d}-\u{1d514}\u{1d516}-\u{1d51c}\u{1d51e}-\u{1d539}\u{1d53b}-\u{1d53e}\u{1d540}-\u{1d544}\u{1d546}\u{1d54a}-\u{1d550}\u{1d552}-\u{1d6a6}\u{1d6a8}-\u{1d6c0}\u{1d6c2}-\u{1d6da}\u{1d6dc}-\u{1d6fa}\u{1d6fc}-\u{1d714}\u{1d716}-\u{1d734}\u{1d736}-\u{1d74e}\u{1d750}-\u{1d76e}\u{1d770}-\u{1d788}\u{1d78a}-\u{1d7a8}\u{1d7aa}-\u{1d7c2}\u{1d7c4}-\u{1d7cb}\u{1df00}-\u{1df81}\u{1df90}-\u{1df96}\u{1dfcd}-\u{1dfff}\u{1e030}-\u{1e06d}\u{1e100}-\u{1e12c}\u{1e137}-\u{1e13d}\u{1e14e}\u{1e290}-\u{1e2ad}\u{1e2c0}-\u{1e2eb}\u{1e4d0}-\u{1e4eb}\u{1e5d0}-\u{1e5ed}\u{1e5f0}\u{1e6c0}-\u{1e6de}\u{1e6e0}-\u{1e6e2}\u{1e6e4}-\u{1e6e5}\u{1e6e7}-\u{1e6ed}\u{1e6f0}-\u{1e6f4}\u{1e6fe}-\u{1e6ff}\u{1e7e0}-\u{1e7e6}\u{1e7e8}-\u{1e7eb}\u{1e7ed}-\u{1e7ee}\u{1e7f0}-\u{1e7fe}\u{1e800}-\u{1e8c4}\u{1e900}-\u{1e943}\u{1e94b}\u{1ee00}-\u{1ee03}\u{1ee05}-\u{1ee1f}\u{1ee21}-\u{1ee22}\u{1ee24}\u{1ee27}\u{1ee29}-\u{1ee32}\u{1ee34}-\u{1ee37}\u{1ee39}\u{1ee3b}\u{1ee42}\u{1ee47}\u{1ee49}\u{1ee4b}\u{1ee4d}-\u{1ee4f}\u{1ee51}-\u{1ee52}\u{1ee54}\u{1ee57}\u{1ee59}\u{1ee5b}\u{1ee5d}\u{1ee5f}\u{1ee61}-\u{1ee62}\u{1ee64}\u{1ee67}-\u{1ee6a}\u{1ee6c}-\u{1ee72}\u{1ee74}-\u{1ee77}\u{1ee79}-\u{1ee7c}\u{1ee7e}\u{1ee80}-\u{1ee89}\u{1ee8b}-\u{1ee9b}\u{1eea1}-\u{1eea3}\u{1eea5}-\u{1eea9}\u{1eeab}-\u{1eebb}\u{20000}-\u{2a6df}\u{2a700}-\u{2b81e}\u{2b820}-\u{2cead}\u{2ceb0}-\u{2ebe0}\u{2ebf0}-\u{2ee5d}\u{2f800}-\u{2fa1d}\u{30000}-\u{3134a}\u{31350}-\u{33479}\u{3d000}-\u{3fc3f}]/
idContinueNonAscii = /[\u{aa}\u{b5}\u{b7}\u{ba}\u{c0}-\u{d6}\u{d8}-\u{f6}\u{f8}-\u{2c1}\u{2c6}-\u{2d1}\u{2e0}-\u{2e4}\u{2ec}\u{2ee}\u{300}-\u{374}\u{376}-\u{377}\u{37b}-\u{37d}\u{37f}\u{386}-\u{38a}\u{38c}\u{38e}-\u{3a1}\u{3a3}-\u{3f5}\u{3f7}-\u{481}\u{483}-\u{487}\u{48a}-\u{52f}\u{531}-\u{556}\u{558}-\u{559}\u{560}-\u{588}\u{58b}-\u{58c}\u{591}-\u{5bd}\u{5bf}\u{5c1}-\u{5c2}\u{5c4}-\u{5c5}\u{5c7}-\u{5c9}\u{5d0}-\u{5ea}\u{5ef}-\u{5f2}\u{610}-\u{61a}\u{620}-\u{669}\u{66e}-\u{6d3}\u{6d5}-\u{6dc}\u{6df}-\u{6e8}\u{6ea}-\u{6fc}\u{6ff}\u{710}-\u{74a}\u{74d}-\u{7b1}\u{7c0}-\u{7f5}\u{7fa}\u{7fd}\u{800}-\u{82d}\u{840}-\u{85b}\u{860}-\u{86a}\u{870}-\u{887}\u{889}-\u{88f}\u{897}-\u{8e1}\u{8e3}-\u{963}\u{966}-\u{96f}\u{971}-\u{983}\u{985}-\u{98c}\u{98f}-\u{990}\u{993}-\u{9a8}\u{9aa}-\u{9b0}\u{9b2}\u{9b6}-\u{9b9}\u{9bc}-\u{9c4}\u{9c7}-\u{9c8}\u{9cb}-\u{9ce}\u{9d7}\u{9dc}-\u{9dd}\u{9df}-\u{9e3}\u{9e6}-\u{9f1}\u{9fc}\u{9fe}\u{a01}-\u{a03}\u{a05}-\u{a0a}\u{a0f}-\u{a10}\u{a13}-\u{a28}\u{a2a}-\u{a30}\u{a32}-\u{a33}\u{a35}-\u{a36}\u{a38}-\u{a39}\u{a3c}\u{a3e}-\u{a42}\u{a47}-\u{a48}\u{a4b}-\u{a4d}\u{a51}\u{a59}-\u{a5c}\u{a5e}\u{a66}-\u{a75}\u{a81}-\u{a83}\u{a85}-\u{a8d}\u{a8f}-\u{a91}\u{a93}-\u{aa8}\u{aaa}-\u{ab0}\u{ab2}-\u{ab3}\u{ab5}-\u{ab9}\u{abc}-\u{ac5}\u{ac7}-\u{ac9}\u{acb}-\u{acd}\u{ad0}\u{ae0}-\u{ae3}\u{ae6}-\u{aef}\u{af9}-\u{aff}\u{b01}-\u{b03}\u{b05}-\u{b0c}\u{b0f}-\u{b10}\u{b13}-\u{b28}\u{b2a}-\u{b30}\u{b32}-\u{b33}\u{b35}-\u{b39}\u{b3c}-\u{b44}\u{b47}-\u{b48}\u{b4b}-\u{b4d}\u{b53}-\u{b57}\u{b5c}-\u{b5d}\u{b5f}-\u{b63}\u{b66}-\u{b6f}\u{b71}\u{b82}-\u{b83}\u{b85}-\u{b8a}\u{b8e}-\u{b90}\u{b92}-\u{b95}\u{b99}-\u{b9a}\u{b9c}\u{b9e}-\u{b9f}\u{ba3}-\u{ba4}\u{ba8}-\u{baa}\u{bae}-\u{bb9}\u{bbe}-\u{bc2}\u{bc6}-\u{bc8}\u{bca}-\u{bcd}\u{bd0}\u{bd7}\u{be6}-\u{bef}\u{c00}-\u{c0c}\u{c0e}-\u{c10}\u{c12}-\u{c28}\u{c2a}-\u{c39}\u{c3c}-\u{c44}\u{c46}-\u{c48}\u{c4a}-\u{c4d}\u{c55}-\u{c56}\u{c58}-\u{c5a}\u{c5c}-\u{c5d}\u{c60}-\u{c63}\u{c66}-\u{c6f}\u{c80}-\u{c83}\u{c85}-\u{c8c}\u{c8e}-\u{c90}\u{c92}-\u{ca8}\u{caa}-\u{cb3}\u{cb5}-\u{cb9}\u{cbc}-\u{cc4}\u{cc6}-\u{cc8}\u{cca}-\u{ccd}\u{cd5}-\u{cd6}\u{cdc}-\u{cde}\u{ce0}-\u{ce3}\u{ce6}-\u{cef}\u{cf1}-\u{cf3}\u{d00}-\u{d0c}\u{d0e}-\u{d10}\u{d12}-\u{d44}\u{d46}-\u{d48}\u{d4a}-\u{d4e}\u{d54}-\u{d57}\u{d5f}-\u{d63}\u{d66}-\u{d6f}\u{d7a}-\u{d7f}\u{d81}-\u{d83}\u{d85}-\u{d96}\u{d9a}-\u{db1}\u{db3}-\u{dbb}\u{dbd}\u{dc0}-\u{dc6}\u{dca}\u{dcf}-\u{dd4}\u{dd6}\u{dd8}-\u{ddf}\u{de6}-\u{def}\u{df2}-\u{df3}\u{e01}-\u{e3a}\u{e40}-\u{e4e}\u{e50}-\u{e59}\u{e81}-\u{e82}\u{e84}\u{e86}-\u{e8a}\u{e8c}-\u{ea3}\u{ea5}\u{ea7}-\u{ebd}\u{ec0}-\u{ec4}\u{ec6}\u{ec8}-\u{ece}\u{ed0}-\u{ed9}\u{edc}-\u{edf}\u{f00}\u{f18}-\u{f19}\u{f20}-\u{f29}\u{f35}\u{f37}\u{f39}\u{f3e}-\u{f47}\u{f49}-\u{f6c}\u{f71}-\u{f84}\u{f86}-\u{f97}\u{f99}-\u{fbc}\u{fc6}\u{1000}-\u{1049}\u{1050}-\u{109d}\u{10a0}-\u{10c5}\u{10c7}\u{10cd}\u{10d0}-\u{10fa}\u{10fc}-\u{1248}\u{124a}-\u{124d}\u{1250}-\u{1256}\u{1258}\u{125a}-\u{125d}\u{1260}-\u{1288}\u{128a}-\u{128d}\u{1290}-\u{12b0}\u{12b2}-\u{12b5}\u{12b8}-\u{12be}\u{12c0}\u{12c2}-\u{12c5}\u{12c8}-\u{12d6}\u{12d8}-\u{1310}\u{1312}-\u{1315}\u{1318}-\u{135a}\u{135d}-\u{135f}\u{1369}-\u{1371}\u{1380}-\u{138f}\u{13a0}-\u{13f5}\u{13f8}-\u{13fd}\u{1401}-\u{166c}\u{166f}-\u{167f}\u{1681}-\u{169a}\u{16a0}-\u{16ea}\u{16ee}-\u{16f8}\u{1700}-\u{1715}\u{171f}-\u{1734}\u{1740}-\u{1753}\u{1760}-\u{176c}\u{176e}-\u{1770}\u{1772}-\u{1773}\u{1780}-\u{17d3}\u{17d7}\u{17dc}-\u{17dd}\u{17e0}-\u{17e9}\u{180b}-\u{180d}\u{180f}-\u{1819}\u{1820}-\u{1878}\u{1880}-\u{18aa}\u{18b0}-\u{18f5}\u{1900}-\u{191e}\u{1920}-\u{192b}\u{1930}-\u{193b}\u{1946}-\u{196d}\u{1970}-\u{1974}\u{1980}-\u{19ab}\u{19b0}-\u{19c9}\u{19d0}-\u{19da}\u{1a00}-\u{1a1b}\u{1a20}-\u{1a5e}\u{1a60}-\u{1a7c}\u{1a7f}-\u{1a89}\u{1a90}-\u{1a99}\u{1aa7}\u{1ab0}-\u{1abd}\u{1abf}-\u{1af0}\u{1b00}-\u{1b4c}\u{1b50}-\u{1b59}\u{1b6b}-\u{1b73}\u{1b80}-\u{1bf3}\u{1c00}-\u{1c37}\u{1c40}-\u{1c49}\u{1c4d}-\u{1c7d}\u{1c80}-\u{1c8a}\u{1c90}-\u{1cba}\u{1cbd}-\u{1cbf}\u{1cd0}-\u{1cd2}\u{1cd4}-\u{1cfa}\u{1d00}-\u{1f15}\u{1f18}-\u{1f1d}\u{1f20}-\u{1f45}\u{1f48}-\u{1f4d}\u{1f50}-\u{1f57}\u{1f59}\u{1f5b}\u{1f5d}\u{1f5f}-\u{1f7d}\u{1f80}-\u{1fb4}\u{1fb6}-\u{1fbc}\u{1fbe}\u{1fc2}-\u{1fc4}\u{1fc6}-\u{1fcc}\u{1fd0}-\u{1fd3}\u{1fd6}-\u{1fdb}\u{1fe0}-\u{1fec}\u{1ff2}-\u{1ff4}\u{1ff6}-\u{1ffc}\u{200c}-\u{200d}\u{203f}-\u{2040}\u{2054}\u{2071}\u{207f}\u{208f}-\u{209f}\u{20d0}-\u{20dc}\u{20e1}\u{20e5}-\u{20f0}\u{2102}\u{2107}\u{210a}-\u{2113}\u{2115}\u{2118}-\u{211d}\u{2124}\u{2126}\u{2128}\u{212a}-\u{2139}\u{213c}-\u{213f}\u{2145}-\u{2149}\u{214e}\u{2160}-\u{2188}\u{2c00}-\u{2ce4}\u{2ceb}-\u{2cf3}\u{2d00}-\u{2d25}\u{2d27}\u{2d2d}\u{2d30}-\u{2d67}\u{2d6f}\u{2d7f}-\u{2d96}\u{2da0}-\u{2da6}\u{2da8}-\u{2dae}\u{2db0}-\u{2db6}\u{2db8}-\u{2dbe}\u{2dc0}-\u{2dc6}\u{2dc8}-\u{2dce}\u{2dd0}-\u{2dd6}\u{2dd8}-\u{2dde}\u{2de0}-\u{2dff}\u{3005}-\u{3007}\u{3021}-\u{302f}\u{3031}-\u{3035}\u{3038}-\u{303c}\u{3041}-\u{3096}\u{3099}-\u{309a}\u{309d}-\u{309f}\u{30a1}-\u{30ff}\u{3105}-\u{312f}\u{3131}-\u{318e}\u{31a0}-\u{31bf}\u{31f0}-\u{31ff}\u{3400}-\u{4dbf}\u{4e00}-\u{a48c}\u{a4d0}-\u{a4fd}\u{a500}-\u{a60c}\u{a610}-\u{a62b}\u{a640}-\u{a66f}\u{a674}-\u{a67d}\u{a67f}-\u{a6f1}\u{a717}-\u{a71f}\u{a722}-\u{a788}\u{a78b}-\u{a7dd}\u{a7e2}\u{a7f1}-\u{a827}\u{a82c}\u{a840}-\u{a873}\u{a880}-\u{a8c5}\u{a8d0}-\u{a8d9}\u{a8e0}-\u{a8f7}\u{a8fb}\u{a8fd}-\u{a92d}\u{a930}-\u{a953}\u{a960}-\u{a97c}\u{a980}-\u{a9c0}\u{a9cf}-\u{a9d9}\u{a9e0}-\u{a9fe}\u{aa00}-\u{aa36}\u{aa40}-\u{aa4d}\u{aa50}-\u{aa59}\u{aa60}-\u{aa76}\u{aa7a}-\u{aac2}\u{aadb}-\u{aadd}\u{aae0}-\u{aaef}\u{aaf2}-\u{aaf6}\u{ab01}-\u{ab06}\u{ab09}-\u{ab0e}\u{ab11}-\u{ab16}\u{ab20}-\u{ab26}\u{ab28}-\u{ab2e}\u{ab30}-\u{ab5a}\u{ab5c}-\u{ab69}\u{ab6c}-\u{ab6d}\u{ab70}-\u{abea}\u{abec}-\u{abed}\u{abf0}-\u{abf9}\u{ac00}-\u{d7a3}\u{d7b0}-\u{d7c6}\u{d7cb}-\u{d7fb}\u{f900}-\u{fa6d}\u{fa70}-\u{fad9}\u{fb00}-\u{fb06}\u{fb13}-\u{fb17}\u{fb1d}-\u{fb28}\u{fb2a}-\u{fb36}\u{fb38}-\u{fb3c}\u{fb3e}\u{fb40}-\u{fb41}\u{fb43}-\u{fb44}\u{fb46}-\u{fbb1}\u{fbd3}-\u{fc5d}\u{fc64}-\u{fd3d}\u{fd50}-\u{fd8f}\u{fd92}-\u{fdc7}\u{fdf0}-\u{fdf9}\u{fe00}-\u{fe0f}\u{fe20}-\u{fe2f}\u{fe33}-\u{fe34}\u{fe4d}-\u{fe4f}\u{fe71}\u{fe73}\u{fe77}\u{fe79}\u{fe7b}\u{fe7d}\u{fe7f}-\u{fefc}\u{ff10}-\u{ff19}\u{ff21}-\u{ff3a}\u{ff3f}\u{ff41}-\u{ff5a}\u{ff65}-\u{ffbe}\u{ffc2}-\u{ffc7}\u{ffca}-\u{ffcf}\u{ffd2}-\u{ffd7}\u{ffda}-\u{ffdc}\u{10000}-\u{1000b}\u{1000d}-\u{10026}\u{10028}-\u{1003a}\u{1003c}-\u{1003d}\u{1003f}-\u{1004d}\u{10050}-\u{1005d}\u{10080}-\u{100fa}\u{10140}-\u{10174}\u{101fd}\u{10280}-\u{1029c}\u{102a0}-\u{102d0}\u{102e0}\u{10300}-\u{1031f}\u{1032d}-\u{1034a}\u{10350}-\u{1037a}\u{10380}-\u{1039d}\u{103a0}-\u{103c3}\u{103c8}-\u{103cf}\u{103d1}-\u{103d5}\u{10400}-\u{1049d}\u{104a0}-\u{104a9}\u{104b0}-\u{104d3}\u{104d8}-\u{104fb}\u{10500}-\u{10527}\u{10530}-\u{10563}\u{10570}-\u{1057a}\u{1057c}-\u{1058a}\u{1058c}-\u{10592}\u{10594}-\u{10595}\u{10597}-\u{105a1}\u{105a3}-\u{105b1}\u{105b3}-\u{105b9}\u{105bb}-\u{105bc}\u{105c0}-\u{105f3}\u{10600}-\u{10736}\u{10740}-\u{10755}\u{10760}-\u{10767}\u{10780}-\u{10785}\u{10787}-\u{107b0}\u{107b2}-\u{107bf}\u{10800}-\u{10805}\u{10808}\u{1080a}-\u{10835}\u{10837}-\u{10838}\u{1083c}\u{1083f}-\u{10855}\u{10860}-\u{10876}\u{10880}-\u{1089e}\u{108e0}-\u{108f2}\u{108f4}-\u{108f5}\u{10900}-\u{10915}\u{10920}-\u{10939}\u{10940}-\u{10959}\u{10980}-\u{109b7}\u{109be}-\u{109bf}\u{10a00}-\u{10a03}\u{10a05}-\u{10a06}\u{10a0c}-\u{10a13}\u{10a15}-\u{10a17}\u{10a19}-\u{10a35}\u{10a38}-\u{10a3a}\u{10a3f}\u{10a60}-\u{10a7c}\u{10a80}-\u{10a9c}\u{10ac0}-\u{10ac7}\u{10ac9}-\u{10ae6}\u{10b00}-\u{10b35}\u{10b40}-\u{10b55}\u{10b60}-\u{10b72}\u{10b80}-\u{10b91}\u{10c00}-\u{10c48}\u{10c80}-\u{10cb2}\u{10cc0}-\u{10cf2}\u{10d00}-\u{10d27}\u{10d30}-\u{10d39}\u{10d40}-\u{10d65}\u{10d69}-\u{10d6d}\u{10d6f}-\u{10d85}\u{10e80}-\u{10ea9}\u{10eab}-\u{10eac}\u{10eb0}-\u{10eb1}\u{10ec2}-\u{10ec7}\u{10ecb}-\u{10ecf}\u{10ed9}-\u{10eee}\u{10ef0}-\u{10f1c}\u{10f27}\u{10f30}-\u{10f50}\u{10f70}-\u{10f85}\u{10fb0}-\u{10fc4}\u{10fe0}-\u{10ff6}\u{11000}-\u{11046}\u{11066}-\u{11075}\u{1107f}-\u{110ba}\u{110c2}\u{110d0}-\u{110e8}\u{110f0}-\u{110f9}\u{11100}-\u{11134}\u{11136}-\u{1113f}\u{11144}-\u{11147}\u{11150}-\u{11173}\u{11176}\u{11180}-\u{111c4}\u{111c9}-\u{111cc}\u{111ce}-\u{111da}\u{111dc}\u{11200}-\u{11211}\u{11213}-\u{11237}\u{1123e}-\u{11241}\u{11280}-\u{11286}\u{11288}\u{1128a}-\u{1128d}\u{1128f}-\u{1129d}\u{1129f}-\u{112a8}\u{112b0}-\u{112ea}\u{112f0}-\u{112f9}\u{11300}-\u{11303}\u{11305}-\u{1130c}\u{1130f}-\u{11310}\u{11313}-\u{11328}\u{1132a}-\u{11330}\u{11332}-\u{11333}\u{11335}-\u{11339}\u{1133b}-\u{11344}\u{11347}-\u{11348}\u{1134b}-\u{1134d}\u{11350}\u{11357}\u{1135d}-\u{11363}\u{11366}-\u{1136c}\u{11370}-\u{11374}\u{11380}-\u{11389}\u{1138b}\u{1138e}\u{11390}-\u{113b5}\u{113b7}-\u{113c0}\u{113c2}\u{113c5}\u{113c7}-\u{113ca}\u{113cc}-\u{113d3}\u{113e1}-\u{113e2}\u{11400}-\u{1144a}\u{11450}-\u{11459}\u{1145e}-\u{11461}\u{11480}-\u{114c5}\u{114c7}\u{114d0}-\u{114d9}\u{11580}-\u{115b5}\u{115b8}-\u{115c0}\u{115d8}-\u{115dd}\u{11600}-\u{11640}\u{11644}\u{11650}-\u{11659}\u{11680}-\u{116b8}\u{116c0}-\u{116c9}\u{116d0}-\u{116e3}\u{11700}-\u{1171a}\u{1171d}-\u{1172b}\u{11730}-\u{11739}\u{11740}-\u{11746}\u{11800}-\u{1183a}\u{118a0}-\u{118e9}\u{118ff}-\u{11906}\u{11909}\u{1190c}-\u{11913}\u{11915}-\u{11916}\u{11918}-\u{11935}\u{11937}-\u{11938}\u{1193b}-\u{11943}\u{11950}-\u{11959}\u{119a0}-\u{119a7}\u{119aa}-\u{119d7}\u{119da}-\u{119e1}\u{119e3}-\u{119e4}\u{11a00}-\u{11a3e}\u{11a47}\u{11a50}-\u{11a99}\u{11a9d}\u{11ab0}-\u{11af8}\u{11b0a}\u{11b60}-\u{11b67}\u{11bc0}-\u{11be0}\u{11bf0}-\u{11bf9}\u{11c00}-\u{11c08}\u{11c0a}-\u{11c36}\u{11c38}-\u{11c40}\u{11c50}-\u{11c59}\u{11c72}-\u{11c8f}\u{11c92}-\u{11ca7}\u{11ca9}-\u{11cb6}\u{11d00}-\u{11d06}\u{11d08}-\u{11d09}\u{11d0b}-\u{11d36}\u{11d3a}\u{11d3c}-\u{11d3d}\u{11d3f}-\u{11d47}\u{11d50}-\u{11d59}\u{11d60}-\u{11d65}\u{11d67}-\u{11d68}\u{11d6a}-\u{11d8e}\u{11d90}-\u{11d91}\u{11d93}-\u{11d98}\u{11da0}-\u{11da9}\u{11db0}-\u{11ddb}\u{11de0}-\u{11de9}\u{11df0}-\u{11df1}\u{11ee0}-\u{11ef6}\u{11f00}-\u{11f10}\u{11f12}-\u{11f3a}\u{11f3e}-\u{11f42}\u{11f50}-\u{11f5a}\u{11fb0}\u{12000}-\u{12399}\u{12400}-\u{1246f}\u{12475}-\u{12543}\u{12550}-\u{12686}\u{12f90}-\u{12ff0}\u{13000}-\u{1342f}\u{13440}-\u{13455}\u{13460}-\u{143fa}\u{14400}-\u{14646}\u{16100}-\u{16139}\u{16800}-\u{16a38}\u{16a40}-\u{16a5e}\u{16a60}-\u{16a69}\u{16a70}-\u{16abe}\u{16ac0}-\u{16ac9}\u{16ad0}-\u{16aed}\u{16af0}-\u{16af4}\u{16b00}-\u{16b36}\u{16b40}-\u{16b43}\u{16b50}-\u{16b59}\u{16b63}-\u{16b77}\u{16b7d}-\u{16b8f}\u{16d40}-\u{16d6c}\u{16d70}-\u{16d79}\u{16e40}-\u{16e7f}\u{16ea0}-\u{16eb8}\u{16ebb}-\u{16ed3}\u{16f00}-\u{16f4a}\u{16f4f}-\u{16f87}\u{16f8f}-\u{16f9f}\u{16fe0}-\u{16fe1}\u{16fe3}-\u{16fe4}\u{16ff0}-\u{16ff6}\u{17000}-\u{18cda}\u{18cff}-\u{18d20}\u{18d80}-\u{18df2}\u{18e00}-\u{19191}\u{191a0}-\u{191d2}\u{1aff0}-\u{1aff3}\u{1aff5}-\u{1affb}\u{1affd}-\u{1affe}\u{1b000}-\u{1b128}\u{1b132}\u{1b150}-\u{1b152}\u{1b155}\u{1b164}-\u{1b168}\u{1b170}-\u{1b2fb}\u{1bc00}-\u{1bc6a}\u{1bc70}-\u{1bc7c}\u{1bc80}-\u{1bc88}\u{1bc90}-\u{1bc99}\u{1bc9d}-\u{1bc9e}\u{1ccf0}-\u{1ccf9}\u{1cf00}-\u{1cf2d}\u{1cf30}-\u{1cf46}\u{1d127}-\u{1d128}\u{1d165}-\u{1d169}\u{1d16d}-\u{1d172}\u{1d17b}-\u{1d182}\u{1d185}-\u{1d18b}\u{1d1aa}-\u{1d1ad}\u{1d242}-\u{1d244}\u{1d250}-\u{1d252}\u{1d25b}-\u{1d25c}\u{1d25f}\u{1d280}-\u{1d281}\u{1d400}-\u{1d454}\u{1d456}-\u{1d49c}\u{1d49e}-\u{1d49f}\u{1d4a2}\u{1d4a5}-\u{1d4a6}\u{1d4a9}-\u{1d4ac}\u{1d4ae}-\u{1d4b9}\u{1d4bb}\u{1d4bd}-\u{1d4c3}\u{1d4c5}-\u{1d505}\u{1d507}-\u{1d50a}\u{1d50d}-\u{1d514}\u{1d516}-\u{1d51c}\u{1d51e}-\u{1d539}\u{1d53b}-\u{1d53e}\u{1d540}-\u{1d544}\u{1d546}\u{1d54a}-\u{1d550}\u{1d552}-\u{1d6a6}\u{1d6a8}-\u{1d6c0}\u{1d6c2}-\u{1d6da}\u{1d6dc}-\u{1d6fa}\u{1d6fc}-\u{1d714}\u{1d716}-\u{1d734}\u{1d736}-\u{1d74e}\u{1d750}-\u{1d76e}\u{1d770}-\u{1d788}\u{1d78a}-\u{1d7a8}\u{1d7aa}-\u{1d7c2}\u{1d7c4}-\u{1d7cb}\u{1d7ce}-\u{1d7ff}\u{1da00}-\u{1da36}\u{1da3b}-\u{1da6c}\u{1da75}\u{1da84}\u{1da9b}-\u{1da9f}\u{1daa1}-\u{1daaf}\u{1df00}-\u{1df81}\u{1df90}-\u{1df96}\u{1dfcd}-\u{1e006}\u{1e008}-\u{1e018}\u{1e01b}-\u{1e021}\u{1e023}-\u{1e024}\u{1e026}-\u{1e02a}\u{1e030}-\u{1e06d}\u{1e08f}\u{1e100}-\u{1e12c}\u{1e130}-\u{1e13d}\u{1e140}-\u{1e149}\u{1e14e}\u{1e290}-\u{1e2ae}\u{1e2c0}-\u{1e2f9}\u{1e4d0}-\u{1e4f9}\u{1e5d0}-\u{1e5fa}\u{1e6c0}-\u{1e6de}\u{1e6e0}-\u{1e6f5}\u{1e6fe}-\u{1e6ff}\u{1e7e0}-\u{1e7e6}\u{1e7e8}-\u{1e7eb}\u{1e7ed}-\u{1e7ee}\u{1e7f0}-\u{1e7fe}\u{1e800}-\u{1e8c4}\u{1e8d0}-\u{1e8d6}\u{1e900}-\u{1e94b}\u{1e950}-\u{1e959}\u{1ee00}-\u{1ee03}\u{1ee05}-\u{1ee1f}\u{1ee21}-\u{1ee22}\u{1ee24}\u{1ee27}\u{1ee29}-\u{1ee32}\u{1ee34}-\u{1ee37}\u{1ee39}\u{1ee3b}\u{1ee42}\u{1ee47}\u{1ee49}\u{1ee4b}\u{1ee4d}-\u{1ee4f}\u{1ee51}-\u{1ee52}\u{1ee54}\u{1ee57}\u{1ee59}\u{1ee5b}\u{1ee5d}\u{1ee5f}\u{1ee61}-\u{1ee62}\u{1ee64}\u{1ee67}-\u{1ee6a}\u{1ee6c}-\u{1ee72}\u{1ee74}-\u{1ee77}\u{1ee79}-\u{1ee7c}\u{1ee7e}\u{1ee80}-\u{1ee89}\u{1ee8b}-\u{1ee9b}\u{1eea1}-\u{1eea3}\u{1eea5}-\u{1eea9}\u{1eeab}-\u{1eebb}\u{1fbf0}-\u{1fbf9}\u{20000}-\u{2a6df}\u{2a700}-\u{2b81e}\u{2b820}-\u{2cead}\u{2ceb0}-\u{2ebe0}\u{2ebf0}-\u{2ee5d}\u{2f800}-\u{2fa1d}\u{30000}-\u{3134a}\u{31350}-\u{33479}\u{3d000}-\u{3fc3f}\u{e0100}-\u{e01ef}]/


:: parser

%input SourceFile;

# Flags shape expressions, types and patterns for the place where they appear. A regular flag
# applies to all parts of a phrase; a lookahead flag only to its leftmost part, so that it does
# not reach operands after the first one.

# NoStruct forbids struct expressions, so that `x {` in the condition of an `if` starts the body.
# Parentheses, brackets and braces clear it.
%flag NoStruct = false;

# StmtStart marks an expression that starts a statement or the body of a match arm, where a
# block-like expression ends the expression unless `.` or `?` follows. InArm marks the body of
# a match arm, where braced macro invocations are not block-like.
%lookahead flag StmtStart = false;
%lookahead flag InArm = false;

# NoBrace forbids a block as the leftmost operand: in a condition, the end of a range and the
# value of `break` cannot start with `{`.
%lookahead flag NoBrace = false;

# NoRange forbids a range that starts with `..` as the leftmost operand, NoLazyBoolean `&&` and
# `||` at the top of an expression.
%lookahead flag NoRange = false;
%lookahead flag NoLazyBoolean = false;

# NoAttr forbids outer attributes in front of the receiver of a postfix operator, so that they
# belong to the outermost operand.
%lookahead flag NoAttr = false;

# InStmt marks items at statement start, where unforced `default` and `safe` without a leading
# visibility are identifiers rather than item qualifiers. StmtBlock separates block-like
# statements from block-like expressions so their lookahead sets do not merge.
%flag InStmt = false;
%flag StmtBlock = false;

# NoInnerAttributes forbids inner attributes in a block (of `if`, `else` and let-else).
%flag NoInnerAttributes = false;

# NoFor forbids a `for<...>` binder at the start of a type.
%lookahead flag NoFor = false;

# NoRest forbids a pattern that is a single rest pattern (`..`). NoMut forbids an identifier
# pattern that starts with `mut`, NoSelf a pattern that is just `self` (in function parameters,
# where it is the self parameter).
%flag NoRest = false;
%lookahead flag NoMut = false;
%lookahead flag NoSelf = false;

# Rules that must not stop an operand, a type or a path from extending to the right use
# resolveShift, the lowest precedence. The operators follow in the section on expressions.
%left resolveShift;

# A block-like expression statement without a semicolon yields to the end of the statement or
# the block (see ExpressionStatement). `?` shifts into a relaxed trait bound after `impl`/`dyn`.
%nonassoc ';' '}' '?';

# Names.

Identifier:
    IDENT | 'auto' | 'bikeshed' | 'default' | 'pin' | 'raw' | 'reuse' | 'safe' | 'union' | 'yeet'
  | 'macro_rules' (?= !StartOfMacroRules)
;

Name -> Name:
    Identifier ;

NameRef -> NameRef:
    Identifier ;

Lifetime -> Lifetime:
    LIFETIME_IDENT
  | LIFETIME_KW
;

LabelLifetime -> Lifetime:
    LIFETIME_IDENT ;

# Contextual keywords accept both their plain and forced (`k#name`) forms in keyword positions.
AutoKw:
    'auto' | FORCED_AUTO_KW ;

BikeshedKw:
    'bikeshed' | FORCED_BIKESHED_KW ;

DefaultKw<InStmt>:
    [!InStmt] 'default'
  | FORCED_DEFAULT_KW
;

MacroRulesKw:
    'macro_rules' (?= StartOfMacroRules)
  | FORCED_MACRO_RULES_KW
;

RawKw:
    'raw' | FORCED_RAW_KW ;

SafeKw<InStmt>:
    [!InStmt] 'safe'
  | FORCED_SAFE_KW
;

UnionKw:
    'union' | FORCED_UNION_KW ;

YeetKw:
    'yeet' | FORCED_YEET_KW ;

# Items.

SourceFile -> SourceFile:
    SHEBANG? FRONTMATTER? InnerAttributes? Items? ;

Items:
    Item
  | Items Item
;

%interface Item;

Item -> Item /* interface */:
    StatementItem
  | MacroInvocationSemi
  | SyntaxError
;

# A macro invocation at the start of a statement is an expression, so statements take all
# items but macro invocations.
StatementItem<InStmt> -> Item /* interface */:
    ConstantItem
  | Enumeration
  | ExternBlock
  | ExternCrate
  | Function
  | Implementation
  | MacroRulesDefinition
  | MacroDefinition
  | Module
  | StaticItem
  | Struct
  | Trait
  | TraitAlias
  | TypeAlias
  | Union
  | UseDeclaration
;

# Syntax errors are recovered from in place of an item, a statement or an element of a
# bracketed list.
SyntaxError -> SyntaxProblem:
    error ;

Module -> Module:
    OuterAttributes? Visibility? 'unsafe'? 'mod' Name ';'
  | OuterAttributes? Visibility? 'unsafe'? 'mod' Name ItemList
;

ItemList -> ItemList:
    '{' .recoveryScope InnerAttributes? Items? '}' ;

ExternCrate -> ExternCrate:
    OuterAttributes? Visibility? 'extern' 'crate' CrateRef AsClause? ';' ;

CrateRef -> NameRef:
    Identifier | 'self' ;

AsClause -> Rename:
    'as' Name
  | 'as' '_'
;

UseDeclaration -> Use:
    OuterAttributes? Visibility? 'use' UseTree ';' ;

UseTree -> UseTree:
    '*'
  | '::' '*'
  | SimplePath '::' '*'
  | UseTreeList
  | '::' UseTreeList
  | SimplePath '::' UseTreeList
  | SimplePath AsClause?
;

UseTreeList -> UseTreeList:
    '{' .recoveryScope (((trees=UseTree | trees=SyntaxError) separator ',')+ ','?)? '}' ;

Function<InStmt> -> Fn:
    OuterAttributes? Visibility FunctionHead<~InStmt> FunctionRest
  | OuterAttributes? FunctionHead FunctionRest
;

FunctionRest:
    Name GenericParams? FunctionParameters FunctionReturnType? WhereClause? (body=Block | ';') ;

# The qualifiers of a function, as a rule that ends with `fn`: inline, every combination of
# qualifiers would get a copy of the states for the rest of the function. `const` cannot
# immediately precede `safe`.
FunctionHead<InStmt>:
    (DefaultKw | 'final')? 'const'? ('async' 'gen'? | 'gen') (SafeKw<~InStmt> | 'unsafe')? FnAbi
  | (DefaultKw | 'final')? 'const' 'unsafe'? FnAbi
  | (DefaultKw | 'final') (SafeKw<~InStmt> | 'unsafe')? FnAbi
  | (SafeKw | 'unsafe')? FnAbi
;

FnAbi:
    Abi? 'fn' ;

Abi -> Abi:
    'extern' STRING? ;

FunctionParameters -> ParamList:
    '(' .recoveryScope ')'
  | '(' .recoveryScope SelfParam ','? ')'
  | '(' .recoveryScope (SelfParam ',')?
        ((params=FunctionParam | params=SyntaxError) separator ',')+ ','? ')'
;

SelfParam -> SelfParam:
    OuterAttributes? '&' Lifetime? 'mut'? SelfName
  | OuterAttributes? 'mut'? SelfName
  | OuterAttributes? 'mut'? SelfName ':' Type
;

SelfName -> Name:
    'self' ;

FunctionParam -> Param:
    OuterAttributes? PatternNoTopAlt<+NoSelf> ':' Type
  | OuterAttributes? PatternNoTopAlt<+NoSelf> ':' '...'
  | OuterAttributes? '...'
;

FunctionReturnType -> RetType:
    '->' Type ;

# Items with optional qualifiers in front of their keyword keep the rest in a rule of its own.
# Inline, every combination of qualifiers would get a copy of the parser states for the rest, in
# every place where items appear.
TypeAlias<InStmt> -> TypeAlias:
    OuterAttributes? Visibility (DefaultKw<~InStmt> | 'final')? 'type' TypeAliasRest
  | OuterAttributes? (DefaultKw | 'final')? 'type' TypeAliasRest
;

TypeAliasRest:
    Name GenericParams? (':' TypeParamBounds?)? WhereClause? ('=' Type WhereClause?)? ';' ;

ConstantItem<InStmt> -> Const:
    OuterAttributes? Visibility (DefaultKw<~InStmt> | 'final')? 'const' ConstantItemRest
  | OuterAttributes? (DefaultKw | 'final')? 'const' ConstantItemRest
;

ConstantItemRest:
    (Name | '_') GenericParams? ':' Type ('=' body=Expression)? WhereClause? ';' ;

StaticItem<InStmt> -> Static:
    OuterAttributes? Visibility (SafeKw<~InStmt> | 'unsafe')? 'static' StaticItemRest
  | OuterAttributes? (SafeKw | 'unsafe')? 'static' StaticItemRest
;

StaticItemRest:
    'mut'? Name ':' Type ('=' body=Expression)? ';' ;

Struct -> Struct:
    OuterAttributes? Visibility? 'struct' Name GenericParams? WhereClause? StructFields
  | OuterAttributes? Visibility? 'struct' Name GenericParams? WhereClause? ';'
  | OuterAttributes? Visibility? 'struct' Name GenericParams? TupleFields WhereClause? ';'
;

StructFields -> RecordFieldList:
    '{' .recoveryScope (((fields=StructField | fields=SyntaxError) separator ',')+ ','?)? '}' ;

StructField -> RecordField:
    OuterAttributes? Visibility? MutRestriction? 'unsafe'? Name ':' Type
        ('=' defaultVal=(Expression -> ConstArg))? ;

TupleFields -> TupleFieldList:
    '(' .recoveryScope (((fields=TupleField | fields=SyntaxError) separator ',')+ ','?)? ')' ;

TupleField -> TupleField:
    OuterAttributes? Visibility? MutRestriction? Type ;

# `mut(crate) x: u8` can only be mutated in the given module.
MutRestriction -> MutRestriction:
    'mut' RestrictionPath ;

Enumeration -> Enum:
    OuterAttributes? Visibility? 'enum' Name GenericParams? WhereClause? EnumVariants ;

EnumVariants -> VariantList:
    '{' .recoveryScope
        (((variants=EnumVariant | variants=SyntaxError) separator ',')+ ','?)? '}' ;

# An enum variant can be unnamed: `_ = 1` reserves a discriminant.
EnumVariant -> Variant:
    OuterAttributes? Visibility? (Name | '_') FieldList? ('=' (Expression -> ConstArg))? ;

%interface FieldList;

FieldList -> FieldList /* interface */:
    StructFields
  | TupleFields
;

Union -> Union:
    OuterAttributes? Visibility? UnionKw Name GenericParams? WhereClause? StructFields ;

Trait -> Trait:
    OuterAttributes? Visibility? ImplRestriction? 'const'? 'unsafe'? AutoKw? 'trait' TraitRest ;

TraitRest:
    Name GenericParams? (':' TypeParamBounds?)? WhereClause? AssociatedItems ;

# `impl(crate) trait T {}` can only be implemented in the given module.
ImplRestriction -> ImplRestriction:
    'impl' (?= StartOfVisibilityRestriction) RestrictionPath ;

RestrictionPath -> VisibilityInner:
    '(' (((('crate' | 'self' | 'super') -> NameRef) -> PathSegment) -> Path) ')'
  | '(' 'in' SimplePath ')'
;

TraitAlias -> Trait:
    OuterAttributes? Visibility? 'const'? 'trait' Name GenericParams? '=' TypeParamBounds?
        WhereClause? ';' ;

# Only trait implementations can be `unsafe` or `default`; `final` is allowed on both.
Implementation<InStmt> -> Impl:
    OuterAttributes? Visibility? 'final'? 'const'? ImplHead InherentImplRest
  | OuterAttributes? Visibility? 'final'? 'const'? 'unsafe'? ImplHead TraitImplRest
  | OuterAttributes? Visibility DefaultKw<~InStmt> 'const'? 'unsafe'? ImplHead TraitImplRest
  | OuterAttributes? DefaultKw 'const'? 'unsafe'? ImplHead TraitImplRest
;

InherentImplRest:
    Type WhereClause? AssociatedItems ;

# The trait of a trait implementation is a path: `impl &T for S {}` is an error.
TraitImplRest:
    '!'? ImplementedTrait 'for' Type WhereClause? AssociatedItems ;

ImplementedTrait -> Type /* interface */:
    TypePath -> PathType ;

# The `<` after `impl` starts either generic parameters or a qualified path, as in
# `impl <T as Trait>::X {}`; a few tokens after it decide.
ImplHead:
    'impl' (?= !StartOfVisibilityRestriction & StartOfGenericParams) GenericParams
  | 'impl' (?= !StartOfVisibilityRestriction & !StartOfGenericParams)
;

# Generic parameters start with `<>`, `<#`, `<const`, or a lifetime or a path identifier segment
# followed by `>`, `,`, `:` or `=`. Anything else starts a qualified path, so `impl <T>::X {}`
# and `impl <Self>::X {}` choose generic parameters rather than a qualified path.
StartOfGenericParams:
    '<' ('>' | '#' | 'const')
  | '<' (Lifetime | PathIdentSegment) ('>' | ',' | ':' | '=')
;

AssociatedItems -> AssocItemList:
    '{' .recoveryScope InnerAttributes? AssociatedItem+? '}' ;

%interface AssocItem;

AssociatedItem -> AssocItem /* interface */:
    MacroInvocationSemi
  | TypeAlias
  | ConstantItem
  | Function
  | SyntaxError
;

ExternBlock -> ExternBlock:
    OuterAttributes? Visibility? 'unsafe'? Abi ExternalItems ;

ExternalItems -> ExternItemList:
    '{' .recoveryScope InnerAttributes? ExternalItem+? '}' ;

%interface ExternItem;

ExternalItem -> ExternItem /* interface */:
    MacroInvocationSemi
  | StaticItem
  | Function
  | TypeAlias
  | SyntaxError
;

# Attributes.

%interface AnyAttr, Meta;

# A list rather than a recursive rule: the nodes that start with attributes keep the order of
# their fields.
OuterAttributes:
    OuterAttribute+ ;

InnerAttributes:
    InnerAttribute
  | InnerAttributes InnerAttribute
;

InnerAttribute -> AnyAttr /* interface */:
    '#' '!' '[' .recoveryScope (Attr | SyntaxError) ']'   -> Attr
  | INNER_DOC_COMMENT                                     -> DocComment
;

OuterAttribute -> AnyAttr /* interface */:
    '#' '[' .recoveryScope (Attr | SyntaxError) ']'   -> Attr
  | OUTER_DOC_COMMENT                                 -> DocComment
;

Attr -> Meta /* interface */:
    Meta
  | 'unsafe' '(' Meta ')'   -> UnsafeMeta
;

Meta -> Meta /* interface */:
    SimplePath                   -> PathMeta
  | SimplePath DelimTokenTree    -> TokenTreeMeta
  | SimplePath '=' Expression    -> KeyValueMeta
;

# Visibility.

Visibility -> Visibility:
    'pub' (?= !StartOfVisibilityRestriction)
  | 'pub' (?= StartOfVisibilityRestriction) RestrictionPath
;

# In a tuple field, `pub (crate::X)` is the visibility `pub` followed by a parenthesized type.
StartOfVisibilityRestriction:
    '(' ('crate' | 'self' | 'super') ')'
  | '(' 'in'
;

# Generics.

GenericParams -> GenericParamList:
    '<' ((GenericParam separator ',')+ ','?)? '>' ;

%interface GenericParam;

GenericParam -> GenericParam /* interface */:
    LifetimeParam
  | TypeParam
  | ConstParam
;

LifetimeParam -> LifetimeParam:
    OuterAttributes? Lifetime (':' LifetimeBounds?)? ;

TypeParam -> TypeParam:
    OuterAttributes? Name (':' TypeParamBounds?)? ('=' defaultType=Type)? ;

ConstParam -> ConstParam:
    OuterAttributes? 'const' Name ':' Type ('=' defaultVal=ConstParamDefault)? ;

ConstParamDefault -> ConstArg:
    GenericArgsConst
  | ((SingleSegmentPath -> PathExpr) -> Expr)
;

SingleSegmentPath -> Path:
    (PathIdentSegment -> PathSegment) ;

WhereClause -> WhereClause:
    'where' ((WhereClauseItem separator ',')+ ','?)? ;

# In `where for<'a> T: Trait<'a>`, the binder belongs to the predicate, not to the type. A type
# after the binder can have a binder of its own: `where for<'a> for<'b> fn(&'a u8, &'b u8): X`.
WhereClauseItem -> WherePred:
    OuterAttributes? Lifetime ':' LifetimeBounds?
  | OuterAttributes? Type<+NoFor> ':' TypeParamBounds?
  | OuterAttributes? ForLifetimes Type ':' TypeParamBounds?
;

LifetimeBounds -> TypeBoundList:
    (LifetimeBound separator '+')+ '+'? ;

LifetimeBound -> TypeBound:
    Lifetime ;

TypeParamBounds -> TypeBoundList:
    (TypeParamBound separator '+')+ '+'? ;

TypeParamBound -> TypeBound:
    Lifetime
  | TraitBound
  | '(' TraitBound ')'
  | 'use' UseBoundGenericArgs
;

# A trait bound can have a binder, a constness and `async`, in this order, or be negative with
# `?` or `!`, which takes none of them.
TraitBound:
    ForLifetimes? BoundConstness? 'async'? (TypePath -> PathType)   %prec resolveShift
  | ('?' | '!') (TypePath -> PathType)   %prec resolveShift
;

BoundConstness:
    'const' | '~' 'const' | '[' 'const' ']' ;

UseBoundGenericArgs -> UseBoundGenericArgs:
    '<' ((UseBoundGenericArg separator ',')+ ','?)? '>' ;

%interface UseBoundGenericArg;

UseBoundGenericArg -> UseBoundGenericArg /* interface */:
    Lifetime
  | NameRef
  | 'Self'   -> NameRef
;

ForLifetimes -> ForBinder:
    'for' GenericParams ;

# Paths.

SimplePath -> Path:
    SimplePathFirstSegment
  | SimplePath '::' SimplePathSegment
;

SimplePathFirstSegment -> PathSegment:
    '::'? PathIdentSegment ;

SimplePathSegment -> PathSegment:
    PathIdentSegment ;

PathIdentSegment -> NameRef:
    Identifier | 'self' | 'super' | 'crate' | 'Self' ;

# A path in an expression or a pattern.
ExpressionPath:
    PathInExpression
  | QualifiedPathInExpression
;

PathInExpression -> Path:
    PathExprFirstSegment
  | PathInExpression '::' PathExprSegment
;

PathExprFirstSegment -> PathSegment:
    '::'? PathIdentSegment PathExprArgs? ;

PathExprSegment -> PathSegment:
    PathIdentSegment PathExprArgs? ;

PathExprArgs:
    GenericArgsTurbofish
  | ParenthesizedArgsTurbofish FunctionReturnTypeNoBounds?
  | ReturnTypeSyntaxTurbofish
;

GenericArgsTurbofish -> GenericArgList:
    TURBOFISH '<' ((GenericArg separator ',')+ ','?)? '>' ;

ParenthesizedArgsTurbofish -> ParenthesizedArgList:
    TURBOFISH '(' .recoveryScope
        (((args=(Type -> TypeArg) | args=SyntaxError) separator ',')+ ','?)? ')' ;

ReturnTypeSyntaxTurbofish -> ReturnTypeSyntax:
    TURBOFISH '(' '..' ')' ;

TypePath -> Path:
    TypePathFirstSegment
  | TypePath '::' TypePathSegment
;

# A segment takes the arguments that follow it: in `x as T<u8>`, `<` starts generic arguments.
TypePathFirstSegment -> PathSegment:
    '::'? PathIdentSegment TypePathArgs?   %prec resolveShift ;

TypePathSegment -> PathSegment:
    PathIdentSegment TypePathArgs?   %prec resolveShift ;

TypePathArgs:
    GenericArgs
  | GenericArgsTurbofish
  | ParenthesizedArgs FunctionReturnTypeNoBounds?
  | ParenthesizedArgsTurbofish FunctionReturnTypeNoBounds?
  | ReturnTypeSyntax
  | ReturnTypeSyntaxTurbofish
;

# Parenthesized arguments are the sugar of the `Fn` traits: `Fn(u8) -> u8`.
ParenthesizedArgs -> ParenthesizedArgList:
    '(' .recoveryScope
        (((args=(Type -> TypeArg) | args=SyntaxError) separator ',')+ ','?)? ')' ;

# Return type notation (`method(..)`) refers to the return type of a method.
ReturnTypeSyntax -> ReturnTypeSyntax:
    '(' '..' ')' ;

GenericArgs -> GenericArgList:
    '<' ((GenericArg separator ',')+ ','?)? '>' ;

%interface GenericArg;

GenericArg -> GenericArg /* interface */:
    Lifetime                                                                  -> LifetimeArg
  | Type                                                                      -> TypeArg
  | GenericArgsConst                                                          -> ConstArg
  | PathIdentSegment TypePathArgs? '=' (Type | GenericArgsConst -> ConstArg)  -> AssocTypeArg
  | PathIdentSegment TypePathArgs? ':' TypeParamBounds?                       -> AssocTypeArg
;

GenericArgsConst -> Expr /* interface */:
    Block
  | ('const' StmtList -> BlockExpr)
  | Literal
  | '-' (Literal -> Expr)   -> PrefixExpr
;

QualifiedPathType -> TypeAnchor:
    '<' selfTy=Type ('as' trait=(TypePath -> PathType))? '>' ;

QualifiedPathInExpression -> Path:
    QualifiedPathStart '::' PathExprSegment
  | QualifiedPathInExpression '::' PathExprSegment
;

QualifiedPathInType -> Path:
    QualifiedPathStart '::' TypePathSegment
  | QualifiedPathInType '::' TypePathSegment
;

QualifiedPathStart -> Path:
    (QualifiedPathType -> PathSegment) ;

# Types.

%interface Type;

Type -> Type /* interface */:
    TypeNoBoundsCore
  | ImplTraitType
  | TraitObjectType
;

TypeNoBounds -> Type /* interface */:
    TypeNoBoundsCore
  | ('impl' (TypeParamBound -> TypeBoundList) -> ImplTraitType)
  | ('impl' -> ImplTraitType)   %prec resolveShift
  | ('dyn' (TypeParamBound -> TypeBoundList) -> DynTraitType)
  | ('dyn' -> DynTraitType)     %prec resolveShift
;

# A type path extends as far as possible: in `Fn() -> T::X` the return type is `T::X`.
TypeNoBoundsCore -> Type /* interface */:
    ParenthesizedType
  | TypePath              %prec resolveShift   -> PathType
  | QualifiedPathInType   %prec resolveShift   -> PathType
  | TupleType
  | NeverType
  | RawPointerType
  | ReferenceType
  | ArrayType
  | SliceType
  | InferredType
  | BareFunctionType
  | [!NoFor] ForType
  | MacroInvocationType
;

ParenthesizedType -> ParenType:
    '(' .recoveryScope (Type | SyntaxError) ')' ;

TupleType -> TupleType:
    '(' .recoveryScope ')'
  | '(' .recoveryScope ((fields=Type | fields=SyntaxError) ',')+
        (fields=Type | fields=SyntaxError)? ')'
;

NeverType -> NeverType:
    '!' ;

RawPointerType -> PtrType:
    '*' 'mut' TypeNoBounds
  | '*' 'const' TypeNoBounds
;

ReferenceType -> RefType:
    '&' Lifetime? 'mut'? TypeNoBounds ;

ArrayType -> ArrayType:
    '[' .recoveryScope Type ';' (Expression -> ConstArg) ']' ;

SliceType -> SliceType:
    '[' .recoveryScope (Type | SyntaxError) ']' ;

InferredType -> InferType:
    '_' ;

ForType -> ForType:
    ForLifetimes ForTypeBody ;

ForTypeBody -> Type /* interface */:
    BareFunctionType
  | TypePath   %prec resolveShift   -> PathType
;

# `impl` and `dyn` without bounds are rejected after parsing.
ImplTraitType -> ImplTraitType:
    'impl' TypeParamBounds
  | 'impl'
;

TraitObjectType -> DynTraitType:
    'dyn' TypeParamBounds
  | 'dyn'
  | BareTraitBounds
;

# A path type, possibly behind a `for<...>` binder, or a lifetime followed by `+` is a trait
# object written without `dyn`.
BareTraitBounds -> TypeBoundList:
    BareTraitFirstBound '+' ((TypeParamBound separator '+')+ '+'?)? ;

BareTraitFirstBound -> TypeBound:
    (TypePath -> PathType)
  | [!NoFor] (ForLifetimes ((TypePath -> PathType) -> Type) -> ForType)
  | Lifetime
;

# `safe fn()` is rejected after parsing.
BareFunctionType -> FnPtrType:
    (SafeKw | 'unsafe')? Abi? 'fn' MaybeNamedFunctionParameters FunctionReturnTypeNoBounds? ;

FunctionReturnTypeNoBounds -> RetType:
    '->' TypeNoBounds ;

MaybeNamedFunctionParameters -> ParamList:
    '(' .recoveryScope ')'
  | '(' .recoveryScope FnPtrSelfParam ','? ')'
  | '(' .recoveryScope (FnPtrSelfParam ',')?
        ((params=MaybeNamedParam | params=SyntaxError) separator ',')+ ','? ')'
;

FnPtrSelfParam -> SelfParam:
    OuterAttributes? 'mut' ('self' -> Name)
  | OuterAttributes? 'mut'? FnPtrSelfName ':' Type
;

FnPtrSelfName -> Name:
    'self' ;

MaybeNamedParam -> Param:
    OuterAttributes? (ParamName ':')? (Type | '...') ;

# The name of a parameter in a function pointer type is reported as a pattern.
ParamName -> Pat /* interface */:
    Name                -> IdentPat
  | '_'                 -> WildcardPat
  | 'mut' Name          -> IdentPat
  | '&' ParamNameLeaf   -> RefPat
  | '&' ParamNameRef    -> RefPat
;

ParamNameRef -> RefPat as Pat:
    '&' ParamNameLeaf ;

ParamNameLeaf -> Pat /* interface */:
    Name   -> IdentPat
  | '_'    -> WildcardPat
;

MacroInvocationType -> MacroType:
    (TypePath '!' DelimTokenTree -> MacroCall) ;

# Patterns.

%interface Pat;

Pattern<NoRest> -> Pat /* interface */:
    PatternNoTopAlt
  | OrPattern
;

OrPattern -> OrPat:
    PatternNoTopAlt ('|' PatternNoTopAlt)+
  | '|' (PatternNoTopAlt separator '|')+
;

PatternNoTopAlt<NoRest> -> Pat /* interface */:
    PatternWithoutRange
  | RangePattern
;

PatternWithoutRange<NoRest> -> Pat /* interface */:
    LiteralPattern
  | IdentifierPattern
  | WildcardPattern
  | [!NoRest] RestPattern
  | ReferencePattern
  | StructPattern
  | TupleStructPattern
  | TuplePattern
  | GroupedPattern
  | SlicePattern
  | PathPattern
  | MacroInvocationPattern
;

LiteralPattern -> LiteralPat:
    Literal
  | '-' Literal
;

IdentifierPattern -> IdentPat:
    'ref' 'mut'? BindingName ('@' PatternNoTopAlt)?
  | [!NoMut] 'mut' BindingName ('@' PatternNoTopAlt)?
  | BindingName ('@' PatternNoTopAlt)?
;

# Bindings have a rule of their own. As plain names, they would share LALR states with the
# parameter names of function pointer types, where an identifier followed by `,` is a type.
BindingName -> Name:
    Identifier ;

WildcardPattern -> WildcardPat:
    '_' ;

RestPattern -> RestPat:
    '..' ;

# In `&mut x`, `mut` belongs to the reference pattern. A range needs parentheses after `&`,
# except for the obsolete `&0...9`.
ReferencePattern -> RefPat:
    '&' PatternWithoutRange<+NoMut>
  | '&' 'mut' PatternWithoutRange
  | '&' 'mut'? ((RangePatternBound '...' RangePatternBound -> RangePat) -> Pat)
;

StructPattern -> RecordPat:
    ExpressionPath StructPatternElements ;

StructPatternElements -> RecordPatFieldList:
    '{' .recoveryScope '}'
  | '{' .recoveryScope StructPatternFieldList ','? '}'
  | '{' .recoveryScope StructPatternFieldList ',' RestPattern '}'
  | '{' .recoveryScope RestPattern '}'
;

StructPatternFieldList:
    (fields=StructPatternField | fields=SyntaxError)
  | StructPatternFieldList ',' (fields=StructPatternField | fields=SyntaxError)
;

StructPatternField -> RecordPatField:
    OuterAttributes? FieldName ':' Pattern
  | OuterAttributes? (('ref'? 'mut'? BindingName -> IdentPat) -> Pat)
;

TupleStructPattern -> TupleStructPat:
    ExpressionPath '(' .recoveryScope
        (((fields=Pattern | fields=SyntaxError) separator ',')+ ','?)? ')' ;

# `(..)` is a tuple pattern with a rest element, not a parenthesized pattern.
TuplePattern -> TuplePat:
    '(' .recoveryScope ')'
  | '(' .recoveryScope fields=(RestPattern -> Pat) ')'
  | '(' .recoveryScope ((fields=Pattern | fields=SyntaxError) ',')+
        (fields=Pattern | fields=SyntaxError)? ')'
;

GroupedPattern -> ParenPat:
    '(' .recoveryScope (Pattern<+NoRest> | SyntaxError) ')' ;

SlicePattern -> SlicePat:
    '[' .recoveryScope (((pats=Pattern | pats=SyntaxError) separator ',')+ ','?)? ']' ;

# A single identifier is an identifier pattern, so a path pattern needs more than that:
# several segments, generic arguments, a leading `::`, or a keyword like `Self`.
PathPattern -> PathPat:
    (PathInExpression '::' PathExprSegment -> Path)
  | (PathPatternSegment -> Path)
  | QualifiedPathInExpression
;

PathPatternSegment -> PathSegment:
    '::' PathIdentSegment PathExprArgs?
  | PathIdentSegment PathExprArgs
  | (('Self' | 'super' | 'crate') -> NameRef)
  | [!NoSelf] ('self' -> NameRef)
;

MacroInvocationPattern -> MacroPat:
    (PathInExpression '!' DelimTokenTree -> MacroCall) ;

RangePattern -> RangePat:
    RangePatternBound ('..=' | '..' | '...') RangePatternBound
  | RangePatternBound '..'
  | ('..=' | '..') RangePatternBound
;

# The bounds of a range are literals or paths; a single identifier is reported as an
# identifier pattern.
RangePatternBound -> Pat /* interface */:
    LiteralPattern
  | (BindingName -> IdentPat)
  | PathPattern
;

# Statements and blocks.

Block<NoInnerAttributes> -> BlockExpr:
    StmtList ;

# The last expression of a block is the block's value, even if it is block-like: in
# `{ a; if b {} }`, the `if` is not a statement.
StmtList<NoInnerAttributes> -> StmtList:
    '{' .recoveryScope ([!NoInnerAttributes] InnerAttributes)? Statements?
        (tailExpr=Expression<+StmtStart> | tailExpr=ExpressionWithBlock<+StmtBlock>)? '}' ;

Statements:
    Statement
  | ';'
  | Statements Statement
  | Statements ';'
;

%interface Stmt;

Statement -> Stmt /* interface */:
    StatementItem<+InStmt>
  | LetStatement
  | ExpressionStatement
  | SyntaxError
;

LetStatement -> LetStmt:
    OuterAttributes? 'super'? 'let' PatternNoTopAlt (':' Type)?
        ('=' initializer=Expression LetElse?)? ';' ;

LetElse -> LetElse:
    'else' Block<+NoInnerAttributes> ;

# A block-like expression ends a statement without a semicolon. It yields to the end of the
# block, where it is the block's value, and to a semicolon, which belongs to it.
ExpressionStatement -> ExprStmt:
    Expression<+StmtStart> ';'
  | ExpressionWithBlock<+StmtBlock> ';'
  | ExpressionWithBlock<+StmtBlock>   %prec resolveShift
;

# Expressions.

%interface Expr;

# Ranges and assignments bind weaker than all other operators and are never the left operand of
# one: in `a..b + c` the range ends with `b + c`, and `a.. + c` is an error.
Expression<NoStruct> -> Expr /* interface */:
    OperatorExpression<+NoRange>   %prec resolveShift
  | RangeExpression
  | AssignmentExpression
  | CompoundAssignmentExpression
;

# The operators that bind tighter than ranges. Jumps and closures take a full expression to
# their right, and a range that starts with `..` can be a right operand: `a == ..b`.
OperatorExpression<NoStruct> -> Expr /* interface */:
    UnaryExpression
  | JumpExpression
  | ClosureExpression
  | ArithmeticOrLogicalExpression
  | ComparisonExpression
  | [!NoLazyBoolean] LazyBooleanExpression
  | TypeCastExpression
  | [!NoRange] PrefixRange -> RangeExpr
;

# Operator precedence, from the weakest to the strongest.
%right '=' '+=' '-=' '*=' '/=' '%=' '&=' '|=' '^=' '<<=' '>>=';
%nonassoc '..' '..=';
%left '||';
%left '&&';
%nonassoc '==' '!=' '<' '>' '<=' '>=';
%left '|';
%left '^';
%left '&';
%left '<<' '>>';
%left '+' '-';
%left '*' '/' '%';
%left 'as';

# Tokens that can start an operand. In front of them, an optional operand (of `return`,
# `break`, a range...) is present.
%nonassoc IDENT LIFETIME_IDENT CHAR BYTE STRING SUFFIXED_STRING BYTE_STRING C_STRING
    INT_NUMBER SUFFIXED_INT FLOAT_NUMBER 'true' 'false' 'self' 'Self' 'super' 'crate' '::'
    TURBOFISH '_' '(' '[' '{' '!' '#' 'else' 'if' 'match' 'loop' 'while' 'for' 'unsafe' 'const'
    'async' 'move' 'static' 'return' 'break' 'continue' 'yield' 'do' 'try' 'gen' 'let' 'auto'
    'bikeshed' 'default' 'pin' 'raw'
    'reuse' 'safe' 'union' 'yeet';

ArithmeticOrLogicalExpression<NoStruct> -> BinExpr:
    lhs=OperatorExpression '+' rhs=OperatorExpression
  | lhs=OperatorExpression '-' rhs=OperatorExpression
  | lhs=OperatorExpression '*' rhs=OperatorExpression
  | lhs=OperatorExpression '/' rhs=OperatorExpression
  | lhs=OperatorExpression '%' rhs=OperatorExpression
  | lhs=OperatorExpression '&' rhs=OperatorExpression
  | lhs=OperatorExpression '|' rhs=OperatorExpression
  | lhs=OperatorExpression '^' rhs=OperatorExpression
  | lhs=OperatorExpression '<<' rhs=OperatorExpression
  | lhs=OperatorExpression '>>' rhs=OperatorExpression
;

ComparisonExpression<NoStruct> -> BinExpr:
    lhs=OperatorExpression '==' rhs=OperatorExpression
  | lhs=OperatorExpression '!=' rhs=OperatorExpression
  | lhs=OperatorExpression '<' rhs=OperatorExpression
  | lhs=OperatorExpression '>' rhs=OperatorExpression
  | lhs=OperatorExpression '<=' rhs=OperatorExpression
  | lhs=OperatorExpression '>=' rhs=OperatorExpression
;

LazyBooleanExpression<NoStruct> -> BinExpr:
    lhs=OperatorExpression '||' rhs=OperatorExpression
  | lhs=OperatorExpression '&&' rhs=OperatorExpression
;

TypeCastExpression<NoStruct> -> CastExpr:
    OperatorExpression 'as' TypeNoBounds ;

AssignmentExpression<NoStruct> -> BinExpr:
    lhs=OperatorExpression<+NoRange> '=' rhs=Expression ;

CompoundAssignmentExpression<NoStruct> -> BinExpr:
    lhs=OperatorExpression<+NoRange> '+=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '-=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '*=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '/=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '%=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '&=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '|=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '^=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '<<=' rhs=Expression
  | lhs=OperatorExpression<+NoRange> '>>=' rhs=Expression
;

# The end of a range is optional and cannot be another range, except one that starts with `..`.
RangeExpression<NoStruct> -> RangeExpr:
    OperatorExpression<+NoRange> '..' RangeEnd<NoBrace: NoStruct, StmtStart: StmtStart>
  | OperatorExpression<+NoRange> '..'   %prec resolveShift
  | OperatorExpression<+NoRange> '..=' RangeEnd<NoBrace: NoStruct, StmtStart: StmtStart>
  | PrefixRange
  | OuterAttributes PrefixRange
;

PrefixRange<NoStruct>:
    '..' RangeEnd<NoBrace: NoStruct, StmtStart: StmtStart>
  | '..'   %prec resolveShift
  | '..=' RangeEnd<NoBrace: NoStruct, StmtStart: StmtStart>
;

# The end of a range takes all operators to its right: `..a + b` is `..(a + b)`. A range that
# starts a statement passes StmtStart on to its end, which can be a block-like expression only
# as a whole: `x..{} - 1;` is an error.
RangeEnd<NoStruct> -> Expr /* interface */:
    OperatorExpression   %prec '..'
  | [StmtStart] ExpressionWithBlock
;

# The condition of `if` and `while` and a match guard can be a let chain: `let` expressions and
# other operands joined by `&&`. A `let` cannot be the operand of anything else.
Condition<NoStruct> -> Expr /* interface */:
    Expression
  | LetChain
;

LetChain<NoStruct> -> Expr /* interface */:
    LetExpression
  | lhs=OperatorExpression<+NoRange> '&&' rhs=LetExpression                         -> BinExpr
  | lhs=LetChain '&&' (rhs=LetExpression | rhs=OperatorExpression<+NoLazyBoolean>)  -> BinExpr
;

# The scrutinee binds tighter than `&&` and `||`, which join or end the chain.
LetExpression<NoStruct> -> LetExpr as Expr:
    OuterAttributes? 'let' Pattern '=' OperatorExpression<+NoLazyBoolean> ;

UnaryExpression<NoStruct> -> Expr /* interface */:
    PostfixExpression
  | AttributedPostfixExpression
  | BorrowExpression
  | DereferenceExpression
  | NegationExpression
;

# A closure, a jump or a range that starts with `..` can be the operand of a prefix operator,
# as in `&|x| x + 1`, `!return x` or `-..5`. All of them take the operators to their right. A
# prefix operator that starts a statement passes StmtStart on to its operand, which can be a
# block-like expression only as a whole: `&{}(1);` is an error, but `&{} - 1;` is fine.
PrefixOperand<NoStruct> -> Expr /* interface */:
    UnaryExpression
  | ClosureExpression
  | JumpExpression
  | PrefixRange -> RangeExpr
  | [StmtStart] ExpressionWithBlock
;

BorrowExpression<NoStruct> -> RefExpr:
    '&' PrefixOperand<StmtStart: StmtStart>
  | '&' 'mut' PrefixOperand<StmtStart: StmtStart>
  | '&' RawKw 'const' PrefixOperand<StmtStart: StmtStart>
  | '&' RawKw 'mut' PrefixOperand<StmtStart: StmtStart>
  | OuterAttributes '&' PrefixOperand
  | OuterAttributes '&' 'mut' PrefixOperand
  | OuterAttributes '&' RawKw 'const' PrefixOperand
  | OuterAttributes '&' RawKw 'mut' PrefixOperand
;

DereferenceExpression<NoStruct> -> PrefixExpr:
    '*' PrefixOperand<StmtStart: StmtStart>
  | OuterAttributes '*' PrefixOperand
;

NegationExpression<NoStruct> -> PrefixExpr:
    '-' PrefixOperand<StmtStart: StmtStart>
  | '!' PrefixOperand<StmtStart: StmtStart>
  | OuterAttributes '-' PrefixOperand
  | OuterAttributes '!' PrefixOperand
;

PostfixExpression<NoStruct> -> Expr /* interface */:
    Callee
  | FieldExpression
;

# `x.f()` is always a method call, so a named field cannot be called directly; a tuple field
# can (`x.0()`).
Callee<NoStruct> -> Expr /* interface */:
    PrimaryExpression
  | MethodCallExpression
  | TupleFieldExpression
  | AwaitExpression
  | CallExpression
  | IndexExpression
  | TryPropagationExpression
;

# A block-like expression that starts a statement can still be followed by `.` and `?`.
DotReceiver<NoStruct> -> Expr /* interface */:
    PostfixExpression
  | [StmtStart] ExpressionWithBlock
;

MethodCallExpression<NoStruct> -> MethodCallExpr:
    receiver=DotReceiver<+NoAttr> '.' PathIdentSegment MethodCallArgs? CallParams ;

MethodCallArgs:
    GenericArgsTurbofish
  | ParenthesizedArgsTurbofish
  | ReturnTypeSyntaxTurbofish
;

FieldExpression<NoStruct> -> FieldExpr:
    DotReceiver<+NoAttr> '.' PathIdentSegment ;

TupleFieldExpression<NoStruct> -> FieldExpr:
    DotReceiver<+NoAttr> '.' (INT_NUMBER -> NameRef) ;

AwaitExpression<NoStruct> -> AwaitExpr:
    DotReceiver<+NoAttr> '.' 'await' ;

TryPropagationExpression<NoStruct> -> TryExpr:
    DotReceiver<+NoAttr> '?' ;

CallExpression<NoStruct> -> CallExpr:
    Callee<+NoAttr> CallParams ;

CallParams -> ArgList:
    '(' .recoveryScope
        (((args=Expression<~NoStruct> | args=SyntaxError) separator ',')+ ','?)? ')' ;

IndexExpression<NoStruct> -> IndexExpr:
    base=PostfixExpression<+NoAttr> '[' .recoveryScope
        (index=Expression<~NoStruct> | index=SyntaxError) ']' ;

# Outer attributes belong to the outermost operand: in `#[a] x.f()?` and `#[a] match x {}.f()`
# they are part of the outermost postfix expression, while the receiver starts after them.
AttributedPostfixExpression<NoStruct> -> Expr /* interface */:
    OuterAttributes receiver=DotReceiver<+NoAttr, StmtStart: StmtStart, InArm: InArm>
        '.' PathIdentSegment MethodCallArgs? CallParams                         -> MethodCallExpr
  | OuterAttributes DotReceiver<+NoAttr, StmtStart: StmtStart, InArm: InArm>
        '.' PathIdentSegment                                                    -> FieldExpr
  | OuterAttributes DotReceiver<+NoAttr, StmtStart: StmtStart, InArm: InArm>
        '.' (INT_NUMBER -> NameRef)                                             -> FieldExpr
  | OuterAttributes DotReceiver<+NoAttr, StmtStart: StmtStart, InArm: InArm>
        '.' 'await'                                                             -> AwaitExpr
  | OuterAttributes DotReceiver<+NoAttr, StmtStart: StmtStart, InArm: InArm>
        '?'                                                                     -> TryExpr
  | OuterAttributes Callee<+NoAttr, StmtStart: StmtStart, InArm: InArm>
        CallParams                                                              -> CallExpr
  | OuterAttributes base=PostfixExpression<+NoAttr, StmtStart: StmtStart, InArm: InArm> '['
        .recoveryScope (index=Expression<~NoStruct> | index=SyntaxError) ']'    -> IndexExpr
;

PrimaryExpression<NoStruct> -> Expr /* interface */:
    LiteralExpression
  | PathExpression
  | GroupedExpression
  | TupleExpression
  | ArrayExpression
  | [!NoStruct] StructExpression
  | ClosureWithBlock
  | AsyncBlockExpression
  | ReturnExpression
  | BreakExpression
  | ContinueExpression
  | YieldExpression
  | YeetExpression
  | UnderscoreExpression
  | MacroInvocationExpression
  | OffsetOfExpression
  | [!StmtStart] ExpressionWithBlock
  | [StmtStart && InArm] MacroInvocationBraces
;

ExpressionWithBlock<StmtBlock> -> Expr /* interface */:
    [!NoBrace] BlockExpression
  | UnsafeBlockExpression
  | ConstBlockExpression
  | TryBlockExpression
  | LabeledBlockExpression
  | IfExpression
  | MatchExpression
  | LoopExpression
  | WhileExpression
  | ForExpression
  | [!InArm] MacroInvocationBraces
;

LiteralExpression -> Literal:
    [!NoAttr] OuterAttributes LiteralToken
  | LiteralToken
;

# Literals in patterns and generic arguments cannot have attributes.
Literal -> Literal:
    LiteralToken ;

LiteralToken:
    CHAR | STRING | SUFFIXED_STRING | BYTE | BYTE_STRING | C_STRING | INT_NUMBER | SUFFIXED_INT
  | FLOAT_NUMBER | 'true' | 'false'
;

# A path followed by `{` is a struct expression wherever struct expressions are allowed.
PathExpression -> PathExpr:
    [!NoAttr] OuterAttributes ExpressionPath   %prec resolveShift
  | ExpressionPath   %prec resolveShift
;

GroupedExpression -> ParenExpr:
    [!NoAttr] OuterAttributes '(' .recoveryScope (Expression<~NoStruct> | SyntaxError) ')'
  | '(' .recoveryScope (Expression<~NoStruct> | SyntaxError) ')'
;

TupleExpression -> TupleExpr:
    [!NoAttr] OuterAttributes TupleElements
  | TupleElements
;

TupleElements:
    '(' .recoveryScope ')'
  | '(' .recoveryScope ((fields=Expression<~NoStruct> | fields=SyntaxError) ',')+
        (fields=Expression<~NoStruct> | fields=SyntaxError)? ')'
;

ArrayExpression -> ArrayExpr:
    [!NoAttr] OuterAttributes ArrayElements
  | ArrayElements
;

ArrayElements:
    '[' .recoveryScope
        (((exprs=Expression<~NoStruct> | exprs=SyntaxError) separator ',')+ ','?)? ']'
  | '[' .recoveryScope exprs=Expression<~NoStruct> ';' exprs=Expression<~NoStruct> ']'
;

UnderscoreExpression -> UnderscoreExpr:
    [!NoAttr] OuterAttributes '_'
  | '_'
;

StructExpression -> RecordExpr:
    [!NoAttr] OuterAttributes ExpressionPath StructExprFields
  | ExpressionPath StructExprFields
;

StructExprFields -> RecordExprFieldList:
    '{' .recoveryScope '}'
  | '{' .recoveryScope StructExprFieldList ','? '}'
  | '{' .recoveryScope StructExprFieldList ',' '..' spread=Expression<~NoStruct>? '}'
  | '{' .recoveryScope '..' spread=Expression<~NoStruct>? '}'
;

StructExprFieldList:
    (fields=StructExprField | fields=SyntaxError)
  | StructExprFieldList ',' (fields=StructExprField | fields=SyntaxError)
;

StructExprField -> RecordExprField:
    OuterAttributes? FieldName ':' Expression<~NoStruct>
  | OuterAttributes? ((((NameRef -> PathSegment) -> Path) -> PathExpr) -> Expr)
;

# A field is named by an identifier or, in a tuple, by its index.
FieldName -> NameRef:
    Identifier | INT_NUMBER ;

MacroInvocationExpression -> MacroExpr:
    [!NoAttr] OuterAttributes MacroCallParens
  | MacroCallParens
;

MacroCallParens -> MacroCall:
    PathInExpression '!' UnbracedTokenTree ;

# Built-in syntax behind a forced keyword: the offset of a (nested) field in a type.
OffsetOfExpression -> OffsetOfExpr:
    [!NoAttr] OuterAttributes OffsetOf
  | OffsetOf
;

OffsetOf:
    OFFSET_OF_KW '(' Type ',' (OffsetOfField separator '.')+ ','? ')' ;

OffsetOfField:
    PathIdentSegment
  | (INT_NUMBER -> NameRef)
;

MacroInvocationBraces<StmtBlock> -> MacroExpr:
    [!NoAttr] OuterAttributes (PathInExpression '!' BracedTokenTree -> MacroCall)
  | (PathInExpression '!' BracedTokenTree -> MacroCall)
;

BlockExpression<StmtBlock> -> BlockExpr:
    [!NoAttr] OuterAttributes StmtList
  | StmtList
;

UnsafeBlockExpression<StmtBlock> -> BlockExpr:
    [!NoAttr] OuterAttributes 'unsafe' StmtList
  | 'unsafe' StmtList
;

ConstBlockExpression<StmtBlock> -> BlockExpr:
    [!NoAttr] OuterAttributes 'const' StmtList
  | 'const' StmtList
;

TryBlockExpression<StmtBlock> -> BlockExpr:
    [!NoAttr] OuterAttributes TryBlockModifier StmtList
  | TryBlockModifier StmtList
;

TryBlockModifier -> TryBlockModifier:
    'try'
  | 'try' BikeshedKw Type
;

LabeledBlockExpression<StmtBlock> -> BlockExpr:
    [!NoAttr] OuterAttributes LoopLabel StmtList
  | LoopLabel StmtList
;

AsyncBlockExpression -> BlockExpr:
    [!NoAttr] OuterAttributes AsyncBlock
  | AsyncBlock
;

AsyncBlock:
    'async' 'move'? StmtList
  | 'async'? 'gen' 'move'? StmtList
;

# An `else if` is a nested IfExpr without attributes.
IfExpression<StmtBlock> -> IfExpr:
    [!NoAttr] OuterAttributes IfChain
  | IfChain
;

IfChain:
    'if' condition=Condition<+NoStruct> thenBranch=Block<+NoInnerAttributes>   %prec resolveShift
  | 'if' condition=Condition<+NoStruct> thenBranch=Block<+NoInnerAttributes>
        'else' elseBranch=Block<+NoInnerAttributes>
  | 'if' condition=Condition<+NoStruct> thenBranch=Block<+NoInnerAttributes>
        'else' elseBranch=(IfChain -> IfExpr)
;

MatchExpression<StmtBlock> -> MatchExpr:
    [!NoAttr] OuterAttributes MatchBody
  | MatchBody
;

MatchBody:
    'match' Expression<+NoStruct> MatchArms ;

MatchArms -> MatchArmList:
    '{' .recoveryScope InnerAttributes? (arms=MatchArm | arms=SyntaxError)+? arms=LastMatchArm?
        '}' ;

# A match arm body ends after a block-like expression, as a statement does, but a macro
# invocation with braces is an operand like any other here: `x => m! {} | y`. Only the last arm
# can end without a comma after another expression.
MatchArm -> MatchArm:
    MatchArmHead ExpressionWithBlock<+InArm, +StmtBlock> ','?
  | MatchArmHead Expression<~NoStruct, +StmtStart, +InArm> ','
;

LastMatchArm -> MatchArm:
    MatchArmHead Expression<~NoStruct, +StmtStart, +InArm> ;

MatchArmHead:
    OuterAttributes? Pattern guard=MatchArmGuard? '=>' ;

MatchArmGuard -> MatchGuard:
    'if' condition=Condition<~NoStruct> ;

LoopExpression<StmtBlock> -> LoopExpr:
    [!NoAttr] OuterAttributes LoopBody
  | LoopBody
;

LoopBody:
    LoopLabel? 'loop' loopBody=Block ;

WhileExpression<StmtBlock> -> WhileExpr:
    [!NoAttr] OuterAttributes WhileBody
  | WhileBody
;

WhileBody:
    LoopLabel? 'while' condition=Condition<+NoStruct> loopBody=Block ;

ForExpression<StmtBlock> -> ForExpr:
    [!NoAttr] OuterAttributes ForBody
  | ForBody
;

ForBody:
    LoopLabel? 'for' (?= !StartOfGenericParams) Pattern
        'in' iterable=Expression<+NoStruct> loopBody=Block ;

LoopLabel -> Label:
    LabelLifetime ':' ;

# A closure with an expression body extends as far to the right as possible; a closure with
# a return type has a block body and is an operand like any other.
ClosureExpression<NoStruct> -> ClosureExpr:
    OuterAttributes? ClosureHead body=Expression ;

ClosureWithBlock -> ClosureExpr:
    [!NoAttr] OuterAttributes ClosureHead FunctionReturnType body=ClosureBlock
  | ClosureHead FunctionReturnType body=ClosureBlock
;

# Like other closure bodies, a block body is reported as an expression.
ClosureBlock -> BlockExpr as Expr:
    StmtList ;

# A closure can be a coroutine (`async`, `gen`, `async gen`). A bare `gen` cannot start a closure,
# and `const` requires `static` before a coroutine qualifier.
ClosureHead:
    ClosureBinder
        ('const' ('static' ClosureCoroutine?)? | 'static' ClosureCoroutine? | ClosureCoroutine)?
        'move'? ClosureParameters
  | 'const' ('static' ClosureCoroutine?)? 'move'? ClosureParameters
  | 'static' ClosureCoroutine? 'move'? ClosureParameters
  | 'async' 'gen'? 'move'? ClosureParameters
  | 'move'? ClosureParameters
;

ClosureCoroutine:
    'async' 'gen'?
  | 'gen'
;

# After `for`, `<` starts either the generic parameters of a closure or a qualified path in the
# pattern of a loop. The same tokens decide as after `impl`: `for <T as Tr>::C in x {}` is a loop.
ClosureBinder -> ForBinder:
    'for' (?= StartOfGenericParams) GenericParams ;

# `||` starts a closure wherever an operand may follow, even an optional one: `return || x`
# returns a closure.
ClosureParameters -> ParamList:
    '||'
  | '|' '|'
  | '|' (params=ClosureParam separator ',')+ ','? '|'
;

ClosureParam -> Param:
    OuterAttributes? PatternNoTopAlt (':' Type)? ;

# Jumps without an operand are ordinary operands (`return.foo()`). With an operand, they
# absorb everything to their right (`return a + b`), see JumpExpression.
ReturnExpression -> ReturnExpr:
    [!NoAttr] OuterAttributes 'return'   %prec resolveShift
  | 'return'   %prec resolveShift
;

BreakExpression -> BreakExpr:
    [!NoAttr] OuterAttributes 'break' LabelLifetime?   %prec resolveShift
  | 'break' LabelLifetime?   %prec resolveShift
;

ContinueExpression -> ContinueExpr:
    [!NoAttr] OuterAttributes 'continue' LabelLifetime?
  | 'continue' LabelLifetime?
;

YieldExpression -> YieldExpr:
    [!NoAttr] OuterAttributes 'yield'   %prec resolveShift
  | 'yield'   %prec resolveShift
;

YeetExpression -> YeetExpr:
    [!NoAttr] OuterAttributes 'do' YeetKw   %prec resolveShift
  | 'do' YeetKw   %prec resolveShift
;

JumpExpression<NoStruct> -> Expr /* interface */:
    OuterAttributes? 'return' Expression<~NoStruct>                                   -> ReturnExpr
  | OuterAttributes? 'break' LabelLifetime? Expression<~NoStruct, NoBrace: NoStruct>  -> BreakExpr
  | OuterAttributes? 'yield' Expression<~NoStruct>                                    -> YieldExpr
  | OuterAttributes? 'become' Expression<~NoStruct>                                   -> BecomeExpr
  | OuterAttributes? 'do' YeetKw Expression<~NoStruct>                                -> YeetExpr
;

# Macros.

# An item-like invocation or definition needs a semicolon, unless its token tree is in braces.
MacroInvocationSemi -> MacroCall:
    OuterAttributes? SimplePath '!' UnbracedTokenTree ';'
  | OuterAttributes? SimplePath '!' BracedTokenTree
;

# `macro_rules!` starts a definition only if a name follows; otherwise it invokes a macro called
# `macro_rules`.
MacroRulesDefinition -> MacroRules:
    OuterAttributes? MacroRulesKw '!' Name UnbracedTokenTree ';'
  | OuterAttributes? MacroRulesKw '!' Name BracedTokenTree
;

StartOfMacroRules:
    '!' (IDENT | 'auto' | 'bikeshed' | 'default' | 'macro_rules' | 'pin' | 'raw' | 'reuse' | 'safe'
      | 'union' | 'yeet') ;

MacroDefinition -> MacroDef:
    OuterAttributes? Visibility? 'macro' Name MacroParameters? BracedTokenTree ;

MacroParameters -> TokenTree:
    '(' TokenTreeItems? ')' ;

DelimTokenTree:
    UnbracedTokenTree
  | BracedTokenTree
;

UnbracedTokenTree -> TokenTree:
    '(' TokenTreeItems? ')'
  | '[' TokenTreeItems? ']'
;

BracedTokenTree -> TokenTree:
    '{' TokenTreeItems? '}' ;

TokenTreeItems:
    TokenTreeItem
  | TokenTreeItems TokenTreeItem
;

TokenTreeItem:
    DelimTokenTree
  | set(~('(' | ')' | '[' | ']' | '{' | '}' | eoi | invalid_token | error | resolveShift
        | TURBOFISH | FORCED_AUTO_KW | FORCED_BIKESHED_KW | FORCED_DEFAULT_KW
        | FORCED_MACRO_RULES_KW | FORCED_RAW_KW | FORCED_SAFE_KW | FORCED_UNION_KW
        | FORCED_YEET_KW | LIFETIME_KW | SUFFIXED_INT | SUFFIXED_STRING))
;

%%

{{define "lexerUses"}}
use super::lexer_impl::Edition;
use super::token::Token;
{{end}}

{{define "stateVars"}}
    /// The edition of the Rust language being tokenized (2024 by default).
    pub edition: Edition,
{{end}}

{{define "initStateVars"}}
        self.state = STATE_START;
{{end}}

{{define "onAfterNext"}}
            tok = self.after_next(tok);
{{end}}

{{define "streamStateVars"}}
    /// The remaining parts of a split token, in reverse order.
    pub(crate) queue: [Symbol; 2],
    pub(crate) queued: usize,
    /// The token after `::`, read to recognize TURBOFISH.
    pub(crate) ahead: Symbol,
    /// The line of ahead.
    pub(crate) ahead_line: usize,
    /// The line of the last token handed out.
    pub(crate) last_line: usize,
{{end}}

{{define "initStreamStateVars"}}
        self.queued = 0;
        self.ahead.symbol = NO_TOKEN;
        self.last_line = 1;
{{end}}

{{define "streamUses"}}
use super::parser::NO_TOKEN;
{{end}}

{{define "parserVars"}}
    // Buffers for error recovery (see parser_impl.rs).
    pub(crate) recover_pos: Vec<usize>,
    pub(crate) closers: Vec<i32>,
{{end}}

{{define "initParserVars"}}
            recover_pos: Vec::new(),
            closers: Vec::new(),
{{end}}

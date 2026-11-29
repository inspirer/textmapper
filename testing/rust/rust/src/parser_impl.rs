//! Error recovery.
//!
//! Error recovery assumes that parentheses, brackets and braces are balanced, as they usually are
//! in code that is being edited. A syntax error is recovered from inside the innermost bracketed
//! list that can hold a broken element (a block, an argument list, the fields of a struct...),
//! which the grammar marks with .recoveryScope, and skipped tokens never end in the middle of a
//! bracketed group.

use crate::Location;
use crate::listener::Listener;
use crate::parser::{
    AFTER_ERR, DEBUG_SYNTAX, EOI_TOKEN, ERR_SYMBOL, NO_TOKEN, Parser, StackEntry, Symbol,
    goto_state, is_recovery_scope_state, reduce_all, symbol_name,
};
use crate::stream::TokenStream;
use crate::token::{NUM_TOKENS, Token};

/// A set of tokens.
type TokenSet = [u8; 1 + NUM_TOKENS / 8];

fn contains(set: &TokenSet, sym: i32) -> bool {
    set[(sym / 8) as usize] & (1 << (sym % 8)) != 0
}

/// Reports whether the symbol closes a bracketed group.
fn is_closing(sym: i32) -> bool {
    sym == Token::R_PAREN as i32 || sym == Token::R_BRACK as i32 || sym == Token::R_CURLY as i32
}

impl Parser {
    /// Skips tokens until one that can follow a syntax error, skipping bracketed groups as a
    /// whole. Returns the end offset of the last skipped token, or 0 if nothing was skipped.
    fn skip_broken_code(&mut self, stream: &mut TokenStream<'_>, recover_syms: &TokenSet) -> usize {
        let mut e = 0;
        let mut closers = std::mem::take(&mut self.closers);
        closers.clear();
        while self.next.symbol != EOI_TOKEN
            && (!closers.is_empty() || !contains(recover_syms, self.next.symbol))
        {
            e = self.skip_token(stream, &mut closers);
        }
        self.closers = closers;
        e
    }

    /// Skips the next token and keeps track of the groups it opens and closes.
    fn skip_token(&mut self, stream: &mut TokenStream<'_>, closers: &mut Vec<i32>) -> usize {
        if DEBUG_SYNTAX {
            eprintln!(
                "skipped while recovering: {} ({})",
                symbol_name(self.next.symbol),
                stream.text(&self.next)
            );
        }
        let t = self.next.symbol;
        if t == Token::L_PAREN as i32 {
            closers.push(Token::R_PAREN as i32);
        } else if t == Token::L_BRACK as i32 {
            closers.push(Token::R_BRACK as i32);
        } else if t == Token::L_CURLY as i32 {
            closers.push(Token::R_CURLY as i32);
        } else if is_closing(t) {
            // A closing bracket closes the innermost group it matches and the groups inside it.
            if let Some(i) = closers.iter().rposition(|&c| c == t) {
                closers.truncate(i);
            }
        }
        let e = self.next.location.end;
        self.next = stream.next(None, -1);
        e
    }

    /// Replaces the broken part of the input with the error symbol. The part covers at least one
    /// token, and the parser resumes at the first token that can follow it in the innermost
    /// recovery scope. The recovery looks beyond the scope only at the end of the input, when the
    /// brackets turn out to be unbalanced, and when the scope's closing bracket comes before
    /// anything that could be reported inside it, as in `#[]`. Returns false if the parser cannot
    /// recover.
    pub(crate) fn recover_from_error<L: Listener>(
        &mut self,
        stream: &mut TokenStream<'_>,
        _listener: &mut L,
        stack: &mut Vec<StackEntry>,
        end_state: i16,
    ) -> bool {
        let mut recover_syms: TokenSet = [0; 1 + NUM_TOKENS / 8];
        let mut recover_pos = std::mem::take(&mut self.recover_pos);
        recover_pos.clear();
        let ret = self.recover(
            stream,
            stack,
            end_state,
            &mut recover_syms,
            &mut recover_pos,
        );
        self.recover_pos = recover_pos;
        ret
    }

    fn recover(
        &mut self,
        stream: &mut TokenStream<'_>,
        stack: &mut Vec<StackEntry>,
        end_state: i16,
        recover_syms: &mut TokenSet,
        recover_pos: &mut Vec<usize>,
    ) -> bool {
        if DEBUG_SYNTAX {
            eprintln!("broke at {}", symbol_name(self.next.symbol));
        }
        let mut in_scope = None; // the number of positions inside the innermost recovery scope
        for size in (1..=stack.len()).rev() {
            if goto_state(stack[size - 1].state, ERR_SYMBOL) == -1 {
                continue;
            }
            recover_pos.push(size);
            if in_scope.is_none() && is_recovery_scope_state(stack[size - 1].state) {
                in_scope = Some(recover_pos.len());
            }
        }
        if recover_pos.is_empty() {
            return false;
        }
        let mut in_scope = in_scope.unwrap_or(recover_pos.len());

        for v in AFTER_ERR {
            let v = v as usize;
            recover_syms[v / 8] |= 1 << (v % 8);
        }
        if self.next.symbol == NO_TOKEN {
            self.next = stream.next(Some(&stack[..]), end_state);
        }
        // By default, insert 'error' in front of the next token.
        let s = self.next.location.begin;
        let mut e = s;
        loop {
            let end_offset = self.skip_broken_code(stream, recover_syms);
            if end_offset > e {
                e = end_offset;
            }
            if DEBUG_SYNTAX {
                eprintln!("trying to recover on {}", symbol_name(self.next.symbol));
            }

            // The range of the problem if the parser resumes at pos.
            let problem = |pos: usize| {
                let (mut start, mut end) = (s, e);
                if pos < stack.len() {
                    if start == end {
                        // Avoid producing syntax problems covering trailing whitespace.
                        end = stack[stack.len() - 1].sym.location.end;
                    }
                    start = stack[pos].sym.location.begin;
                }
                (start, end)
            };
            let positions = if self.next.symbol == EOI_TOKEN {
                &recover_pos[..]
            } else {
                &recover_pos[..in_scope]
            };
            let mut matching_pos = 0;
            let mut empty_pos = 0;
            for &pos in positions {
                let state = goto_state(stack[pos - 1].state, ERR_SYMBOL);
                if !reduce_all(&stack[..pos], state, self.next.symbol, end_state).1 {
                    continue;
                }
                let (start, end) = problem(pos);
                if start < end {
                    matching_pos = pos;
                    break;
                }
                if empty_pos == 0 {
                    empty_pos = pos;
                    if !is_closing(self.next.symbol) {
                        break;
                    }
                }
            }
            if matching_pos == 0 && empty_pos != 0 {
                if self.next.symbol == EOI_TOKEN {
                    matching_pos = empty_pos;
                } else if !is_closing(self.next.symbol) {
                    // A problem covers at least one token, such as an extra separator.
                    let mut closers = std::mem::take(&mut self.closers);
                    closers.clear();
                    e = self.skip_token(stream, &mut closers);
                    while !closers.is_empty() && self.next.symbol != EOI_TOKEN {
                        e = self.skip_token(stream, &mut closers);
                    }
                    self.closers = closers;
                    continue;
                } else if in_scope < recover_pos.len() {
                    // Nothing inside the brackets can be reported: the enclosing list reports them.
                    in_scope = recover_pos.len();
                    continue;
                }
            }
            if matching_pos == 0 {
                if self.next.symbol == EOI_TOKEN {
                    return false;
                }
                let sym = self.next.symbol as usize;
                recover_syms[sym / 8] &= !(1 << (sym % 8));
                continue;
            }
            let (start, end) = problem(matching_pos);
            if DEBUG_SYNTAX {
                for i in (matching_pos..stack.len()).rev() {
                    eprintln!("dropped from stack: {}", symbol_name(stack[i].sym.symbol));
                }
                eprintln!("recovered");
            }
            let state = goto_state(stack[matching_pos - 1].state, ERR_SYMBOL);
            stack.truncate(matching_pos);
            stack.push(StackEntry {
                sym: Symbol {
                    symbol: ERR_SYMBOL,
                    location: Location::new(start, end),
                },
                state,
            });
            return true;
        }
    }
}

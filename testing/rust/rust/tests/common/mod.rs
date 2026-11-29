use rust::Edition;

/// Returns the edition requested by a test input: inputs are parsed with the 2024 edition unless
/// they start with "//@ edition:YYYY" (possibly after "/*no expectations*/").
pub fn edition(input: &str) -> Edition {
    let input = input.strip_prefix("/*no expectations*/ ").unwrap_or(input);
    match input.strip_prefix("//@ edition:") {
        Some(rest) => {
            let year = rest.get(..4).and_then(|y| y.parse().ok()).unwrap_or(0);
            Edition::from_year(year).unwrap_or_else(|| panic!("bad edition in {input:?}"))
        }
        None => Edition::Edition2024,
    }
}

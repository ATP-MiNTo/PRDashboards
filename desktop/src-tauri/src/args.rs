//! The command line and the environment the shell reads once at start.

pub const DEFAULT_PORT: u16 = 4317;

/// `--port N` or `--port=N`. Anything else is ignored; a bad number is an error.
pub fn parse_port(args: &[String]) -> Result<u16, String> {
    let mut port = DEFAULT_PORT;
    let mut it = args.iter().skip(1);
    while let Some(arg) = it.next() {
        let value = if arg == "--port" {
            it.next().map(String::as_str)
        } else if let Some(v) = arg.strip_prefix("--port=") {
            Some(v)
        } else {
            continue;
        };
        port = value
            .and_then(|v| v.parse::<u16>().ok())
            .filter(|p| *p >= 1)
            .ok_or_else(|| "--port needs a whole number from 1 to 65535.".to_string())?;
    }
    Ok(port)
}

/// `HOMEBASE` is on only when it is exactly "1".
pub fn homebase_from(value: Option<&str>) -> bool {
    value == Some("1")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn args(list: &[&str]) -> Vec<String> {
        std::iter::once("app")
            .chain(list.iter().copied())
            .map(str::to_owned)
            .collect()
    }

    #[test]
    fn homebase_is_on_only_for_exactly_one() {
        assert!(homebase_from(Some("1")));
        for off in [
            None,
            Some("0"),
            Some("true"),
            Some(""),
            Some("11"),
            Some(" 1"),
        ] {
            assert!(!homebase_from(off), "{off:?}");
        }
    }

    #[test]
    fn port_argument() {
        assert_eq!(parse_port(&args(&[])), Ok(4317));
        assert_eq!(parse_port(&args(&["--port", "8080"])), Ok(8080));
        assert_eq!(parse_port(&args(&["--port=9000"])), Ok(9000));
        assert_eq!(parse_port(&args(&["--other", "--port", "1"])), Ok(1));
        assert_eq!(parse_port(&args(&["--port", "65535"])), Ok(65535));
        for bad in [
            &["--port"][..],
            &["--port", "0"],
            &["--port", "65536"],
            &["--port", "-1"],
            &["--port", "x"],
            &["--port="],
        ] {
            assert!(parse_port(&args(bad)).is_err(), "{bad:?}");
        }
    }
}

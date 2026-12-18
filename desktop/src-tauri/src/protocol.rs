//! The JSON-lines protocol with the sidecar, as in docs/features/updates.md.
//!
//! App to shell (the sidecar's stdout): `ready`, `running`, `check`, `install`. Shell to app (its
//! stdin): `update-state`. A line that is not JSON, or has an unknown type, is ignored. Nothing of
//! a line is ever logged: the `ready` URL holds the one-time launch token.

use serde::Serialize;
use serde_json::Value;

/// The largest `notes` the app accepts.
pub const MAX_NOTES: usize = 512 * 1024;
/// The app refuses a line over 1 MiB. Stay clear of it, JSON escaping included.
pub const MAX_LINE: usize = 1024 * 1024 - 4096;

#[derive(Debug, PartialEq, Eq)]
pub enum Event {
    Ready { url: String },
    Running,
    Check,
    Install,
    Ignored,
}

/// Reads one line of the sidecar's stdout.
pub fn parse_line(line: &str) -> Event {
    let Ok(value) = serde_json::from_str::<Value>(line) else {
        return Event::Ignored;
    };
    match value.get("type").and_then(Value::as_str) {
        Some("ready") => match value.get("url").and_then(Value::as_str) {
            Some(url) => Event::Ready {
                url: url.to_owned(),
            },
            None => Event::Ignored,
        },
        Some("running") => Event::Running,
        Some("check") => Event::Check,
        Some("install") => Event::Install,
        _ => Event::Ignored,
    }
}

/// What the shell tells the app about the update.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum UpdateMsg {
    Checking,
    None,
    Available {
        version: String,
        date: Option<String>,
        notes: Option<String>,
    },
    Installing,
    Error(String),
}

#[derive(Serialize)]
struct Line<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    state: &'static str,
    #[serde(skip_serializing_if = "Option::is_none")]
    version: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    date: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    notes: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    message: Option<&'a str>,
}

/// Cuts `notes` to at most `max` bytes, at a line boundary when there is one.
pub fn cap_notes(notes: &str, max: usize) -> &str {
    if notes.len() <= max {
        return notes;
    }
    let mut end = max;
    while !notes.is_char_boundary(end) {
        end -= 1;
    }
    let head = &notes[..end];
    // Keep whole lines: drop the partial last one (when the cut fell exactly on a line end the
    // next character is a newline, and nothing is lost).
    if notes.as_bytes().get(end) == Some(&b'\n') {
        return head;
    }
    match head.rfind('\n') {
        Some(at) => &head[..at],
        None => head,
    }
}

impl UpdateMsg {
    /// The line to write, with its newline. `notes` is cut to 512 KiB, and further when the
    /// escaped line would still be over the limit.
    pub fn to_line(&self) -> String {
        let (state, version, date, notes, message) = match self {
            UpdateMsg::Checking => ("checking", None, None, None, None),
            UpdateMsg::None => ("none", None, None, None, None),
            UpdateMsg::Installing => ("installing", None, None, None, None),
            UpdateMsg::Error(m) => ("error", None, None, None, Some(m.as_str())),
            UpdateMsg::Available {
                version,
                date,
                notes,
            } => (
                "available",
                Some(version.as_str()),
                date.as_deref(),
                notes.as_deref(),
                None,
            ),
        };
        let mut cap = MAX_NOTES;
        loop {
            let notes = notes.map(|n| cap_notes(n, cap));
            let mut line = serde_json::to_string(&Line {
                kind: "update-state",
                state,
                version,
                date,
                notes,
                message,
            })
            .unwrap_or_default();
            if line.len() <= MAX_LINE || cap == 0 {
                line.push('\n');
                return line;
            }
            cap /= 2;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn parses_the_four_lines() {
        assert_eq!(
            parse_line(r#"{"type":"ready","url":"http://127.0.0.1:4317/auth/launch#t=x"}"#),
            Event::Ready {
                url: "http://127.0.0.1:4317/auth/launch#t=x".into()
            }
        );
        assert_eq!(parse_line(r#"{"type":"running"}"#), Event::Running);
        assert_eq!(parse_line(r#"{"type":"check"}"#), Event::Check);
        assert_eq!(
            parse_line(r#"{"type":"install","extra":1}"#),
            Event::Install
        );
    }

    #[test]
    fn ignores_everything_else() {
        for line in [
            "",
            "not json",
            "[]",
            "42",
            r#"{"type":"ready"}"#,
            r#"{"type":"ready","url":5}"#,
            r#"{"type":"other"}"#,
            r#"{"type":7}"#,
            r#"{"state":"x"}"#,
        ] {
            assert_eq!(parse_line(line), Event::Ignored, "{line:?}");
        }
    }

    fn value(msg: &UpdateMsg) -> Value {
        let line = msg.to_line();
        assert!(line.ends_with('\n') && !line[..line.len() - 1].contains('\n'));
        serde_json::from_str(&line).unwrap()
    }

    #[test]
    fn writes_the_states() {
        assert_eq!(
            value(&UpdateMsg::Checking),
            json!({"type":"update-state","state":"checking"})
        );
        assert_eq!(value(&UpdateMsg::None)["state"], "none");
        assert_eq!(value(&UpdateMsg::Installing)["state"], "installing");
        assert_eq!(
            value(&UpdateMsg::Error(
                "Updates are not set up in this build.".into()
            )),
            json!({"type":"update-state","state":"error","message":"Updates are not set up in this build."})
        );
        assert_eq!(
            value(&UpdateMsg::Available {
                version: "2.13.0".into(),
                date: Some("2027-01-02".into()),
                notes: Some("## [2.13.0] - 2027-01-02\n\n- x\n".into()),
            }),
            json!({"type":"update-state","state":"available","version":"2.13.0","date":"2027-01-02","notes":"## [2.13.0] - 2027-01-02\n\n- x\n"})
        );
        assert_eq!(
            value(&UpdateMsg::Available {
                version: "2.13.0".into(),
                date: None,
                notes: None
            }),
            json!({"type":"update-state","state":"available","version":"2.13.0"})
        );
    }

    #[test]
    fn notes_are_cut_at_a_line_boundary() {
        assert_eq!(cap_notes("abc\ndef\n", 100), "abc\ndef\n");
        assert_eq!(cap_notes("abc\ndef\nghi", 9), "abc\ndef");
        assert_eq!(cap_notes("abc\ndef\nghi", 7), "abc\ndef");
        assert_eq!(cap_notes("abc\ndef\nghi", 8), "abc\ndef");
        assert_eq!(cap_notes("abcdefgh", 4), "abcd");
        // A multi-byte character is never split.
        assert_eq!(cap_notes("aé", 2), "a");
        assert_eq!(cap_notes("", 0), "");
    }

    #[test]
    fn a_huge_note_stays_under_both_limits() {
        let line_text = "- an item with \"quotes\" and a back\\slash\n";
        let notes = line_text.repeat(40_000); // about 1.5 MB, heavy on escapes
        let msg = UpdateMsg::Available {
            version: "9.9.9".into(),
            date: None,
            notes: Some(notes),
        };
        let line = msg.to_line();
        assert!(line.len() <= MAX_LINE + 1, "{}", line.len());
        let v: Value = serde_json::from_str(&line).unwrap();
        let n = v["notes"].as_str().unwrap();
        assert!(n.len() <= MAX_NOTES);
        assert!(n.ends_with("slash"), "cut at a line boundary");
    }
}

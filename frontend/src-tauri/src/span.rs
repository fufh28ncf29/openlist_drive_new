pub const MAX: u64 = 4 * 1024 * 1024;
pub fn range(value: Option<&str>) -> Option<String> {
    let (unit, bytes) = value.unwrap_or("bytes=0-").trim().split_once('=')?;
    if !unit.eq_ignore_ascii_case("bytes") {
        return None;
    }
    let (start, end) = bytes.split_once('-')?;
    if !start.bytes().chain(end.bytes()).all(|c| c.is_ascii_digit()) {
        return None;
    }
    if start.is_empty() {
        let count = end.parse::<u64>().ok()?;
        return (1..=MAX)
            .contains(&count)
            .then(|| format!("bytes=-{count}"));
    }
    let first = start.parse::<u64>().ok()?;
    let cap = first.checked_add(MAX - 1)?;
    let last = if end.is_empty() {
        cap
    } else {
        end.parse::<u64>().ok()?.min(cap)
    };
    (first <= last).then(|| format!("bytes={first}-{last}"))
}

pub fn endpoint(key: &str) -> Option<String> {
    let id = key.strip_prefix("compat-").unwrap_or(key);
    if id.len() != 64 || !id.bytes().all(|c| c.is_ascii_hexdigit()) {
        return None;
    }
    Some(if id == key {
        format!("files/{id}/content")
    } else {
        format!("artifacts/{id}")
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn seek_and_suffix() {
        assert_eq!(range(Some("Bytes=2-3")).unwrap(), "bytes=2-3");
        assert_eq!(range(None).unwrap(), "bytes=0-4194303");
        assert_eq!(range(Some("bytes=8-9000000")).unwrap(), "bytes=8-4194311");
        assert_eq!(range(Some("bytes=-32")).unwrap(), "bytes=-32");
        for bad in [
            "bytes=-0",
            "bytes=9-2",
            "bytes=1-3,6-9",
            "bytes=-4194305",
            "bytes=+1-",
            "bytes=18446744073709551615-",
            "bytes=-",
            "items=1-",
        ] {
            assert!(range(Some(bad)).is_none(), "{bad}")
        }
    }
    #[test]
    fn opaque_media_only() {
        let id = "a".repeat(64);
        assert_eq!(endpoint(&id).unwrap(), format!("files/{id}/content"));
        assert_eq!(
            endpoint(&format!("compat-{id}")).unwrap(),
            format!("artifacts/{id}")
        );
        assert!(endpoint(&format!("../{id}")).is_none());
        assert!(endpoint(&format!("compat-{id}?x")).is_none());
    }
}

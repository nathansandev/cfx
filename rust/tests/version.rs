#[test]
fn release_version_matches_build_metadata() {
    if let Ok(expected) = std::env::var("CFX_EXPECT_VERSION") {
        assert_eq!(cfx::VERSION, expected);
    }
    assert!(!cfx::VERSION.is_empty());
}

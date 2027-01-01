# Vendored SQLite driver

Herald vendors `github.com/mattn/go-sqlite3` v1.14.44 and replaces the bundled
SQLite amalgamation with SQLCipher 4.6.1 community. The driver applies a raw
32-byte `_pragma_key` immediately after `sqlite3_open_v2`, before any other
statement. See `LICENSE` for the Go driver and `SQLCIPHER_LICENSE.md` for
SQLCipher.

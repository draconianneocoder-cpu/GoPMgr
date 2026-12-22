package sqlite3

/*
// make go-sqlite3 use embedded library without code changes
#cgo CFLAGS: -DUSE_LIBSQLITE3

// enable encryption codec in sqlite
#cgo CFLAGS: -DSQLITE_HAS_CODEC

// register SQLCipher with SQLite at start-up (required since SQLCipher 4.7)
#cgo CFLAGS: -DSQLITE_EXTRA_INIT=sqlcipher_extra_init
#cgo CFLAGS: -DSQLITE_EXTRA_SHUTDOWN=sqlcipher_extra_shutdown

// GoPMgr: since SQLCipher 4.21, also run that set-up inside SQLite's own
// initialisation mutex, so a connection opened concurrently cannot reach
// the codec before the crypto provider is ready (upstream's recommendation).
#cgo CFLAGS: -DSQLITE_EXTRA_INIT_MUTEXED=sqlcipher_extra_init

// GoPMgr: distrust the schema of every file, and refuse the SQL that can
// corrupt one. With trusted_schema off, a view, trigger, CHECK, DEFAULT,
// index or generated column in a file may call only functions and virtual
// tables marked safe for it. Defensive mode refuses writable_schema, writes
// to shadow tables and sqlite_dbpage. Set at compile time so that no
// connection, however it is opened, can miss them.
#cgo CFLAGS: -DSQLITE_TRUSTED_SCHEMA=0
#cgo CFLAGS: -DSQLITE_DEFAULT_DEFENSIVE

// GoPMgr: empty the drive's own cache at every checkpoint on macOS, so that a
// power loss afterwards cannot take back a commit that was already synced.
// Other systems ignore it. Set at compile time for the same reason.
#cgo CFLAGS: -DSQLITE_DEFAULT_CKPTFULLFSYNC=1

// use memory for temporay storage in sqlite
#cgo CFLAGS: -DSQLITE_TEMP_STORE=2

// use libtomcrypt implementation in sqlcipher
#cgo CFLAGS: -DSQLCIPHER_CRYPTO_LIBTOMCRYPT

// disable anything "not portable" in libtomcrypt
#cgo CFLAGS: -DLTC_NO_ASM

// disable assertions
#cgo CFLAGS: -DNDEBUG

// set operating specific sqlite flags
#cgo linux CFLAGS: -DSQLITE_OS_UNIX=1
#cgo windows CFLAGS: -DSQLITE_OS_WIN=1

// gopmgr_rng.c seeds the provider from the Windows system generator
#cgo windows LDFLAGS: -lbcrypt
*/
import "C"

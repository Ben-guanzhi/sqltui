package oraclebe

// dbcore/oracle only registers the go-ora database/sql driver under the
// `oracle` build tag. The Oracle process plugin is the dedicated home for
// that driver, so register it whenever oraclebe is linked, independent of
// build tags.
import _ "github.com/sijms/go-ora/v2"

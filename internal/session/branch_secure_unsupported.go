//go:build !darwin && !linux

package session

import (
	"errors"
	"os"
)

var errUnsupportedPublication = errors.New("secure journal publication is unsupported on this platform")

func (*secureRoot) publicationHooks() securePathHooks   { return securePathHooks{} }
func (*secureRoot) syncJournalFile(*os.File) error      { return errUnsupportedPublication }
func (*secureRoot) syncJournalDirectory(*os.File) error { return errUnsupportedPublication }
func (*secureRoot) checkJournalRoute(string, *os.File, string, *os.File) error {
	return errUnsupportedPublication
}
func checkJournalEntry(*os.File, string, *os.File) error {
	return errUnsupportedPublication
}
func unlinkJournalStage(*os.File, string) error             { return errUnsupportedPublication }
func renameJournalNoReplace(*os.File, string, string) error { return errUnsupportedPublication }

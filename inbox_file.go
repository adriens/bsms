package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// inboxFileS is the JSON Lines file of the received SMS; empty: none
// (data-model.md, Réglage inbox.file).
const inboxFileS = "inbox.file"

// expandInboxFile develops ~ and refuses a relative path; "" stays "".
func expandInboxFile(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if s == "~" || strings.HasPrefix(s, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		s = filepath.Join(home, s[1:])
	}
	if !filepath.IsAbs(s) {
		return "", usagef("fichier des SMS reçus invalide : %q (un chemin absolu, ex. ~/.local/share/bsms/inbox.jsonl)", s)
	}
	return filepath.Clean(s), nil
}

// appendInboxFile adds the received SMS id to the file at path, as the
// object of inbox list --json on one line, in a single write at the end of
// the file (research R4). The file is opened for each SMS, so that a file
// truncated or recreated by logrotate is followed.
func (st *store) appendInboxFile(path string, id int64) error {
	r, err := st.getReceived(id)
	if err != nil {
		return err
	}
	js, _, err := st.receivedWithSenders([]receivedSMS{r})
	if err != nil {
		return err
	}
	var line bytes.Buffer
	if err := printJSONLine(&line, js[0]); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(line.Bytes()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

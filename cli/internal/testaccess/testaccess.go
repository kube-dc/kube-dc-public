// Package testaccess changes who may use a file or folder, for tests of the
// credential store that run on every system: mode bits on Unix, access control
// lists on Windows. What a test changed is put back when it ends.
package testaccess

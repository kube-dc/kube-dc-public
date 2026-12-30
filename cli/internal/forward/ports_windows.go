package forward

import "golang.org/x/sys/windows"

// portTaken: another program listens on the port. syscall's own value is
// not the one that Windows gives.
var portTaken error = windows.WSAEADDRINUSE

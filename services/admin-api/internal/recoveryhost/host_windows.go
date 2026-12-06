package recoveryhost

import "golang.org/x/sys/windows"

func elevated() bool {
	token := windows.GetCurrentProcessToken()
	admin, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil || !token.IsElevated() {
		return false
	}
	member, err := windows.Token(0).IsMember(admin)
	return err == nil && member
}

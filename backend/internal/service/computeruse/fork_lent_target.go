package computeruse

// Fork: lend seam (FORK.md, "Lent computer use checks the chat's target").
// Upstream forwards every call to a lending Mac before checkTarget runs, so a
// chat set up on Mac A would send its clicks and keystrokes (with A's
// coordinates and window IDs) to Mac B once B lends its screen. The fork
// applies the same check to the lender: a nonempty target that is not the
// lending Mac's host ID is refused with COMPUTER_USE_TARGET_CHANGED before
// anything is sent. An empty target (a terminal, curl) is not checked.
func (s *Service) forkCheckLentTarget(expected string) error {
	hostID, mac, on := s.lentTarget()
	if !on {
		return nil
	}
	_, err := checkTarget(expected, &RemoteTarget{HostID: hostID, Label: mac}, "")
	return err
}

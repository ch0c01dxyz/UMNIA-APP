//go:build !linux || !umnia_vm_pin

package main

func configureVMRecovery(database) (vmRecovery, error) { return nil, nil }

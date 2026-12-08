package proc

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Args returns a live process's arguments, its command line split as programs split their own, or
// alive false when there is no such process or it has ended (a handle to it can keep it in the process
// table). A process Windows will not let this user query (another user's, or a system service) is
// reported alive with no arguments, since it cannot be a browser this user started.
func Args(pid int) (args []string, alive bool, err error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	switch {
	case errors.Is(err, windows.ERROR_INVALID_PARAMETER):
		return nil, false, nil // no such process
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return nil, true, nil
	case err != nil:
		return nil, false, err
	}

	defer windows.CloseHandle(handle)

	if ended(handle) {
		return nil, false, nil
	}

	line, err := commandLine(handle)
	if err != nil {
		if ended(handle) {
			return nil, false, nil // it ended in between
		}

		return nil, false, err
	}

	args, err = windows.DecomposeCommandLine(line)

	return args, err == nil, err
}

// ended reports whether the process handle has exited.
func ended(handle windows.Handle) bool {
	event, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && event == windows.WAIT_OBJECT_0
}

// commandLine reads the process's command line from the kernel (Windows 8.1 and later): the first call
// gives the size, the second a UNICODE_STRING followed by the text it points to.
func commandLine(handle windows.Handle) (string, error) {
	var size uint32

	err := windows.NtQueryInformationProcess(handle, windows.ProcessCommandLineInformation, nil, 0, &size)
	if size == 0 {
		return "", err
	}

	buffer := make([]byte, size)
	if err := windows.NtQueryInformationProcess(handle, windows.ProcessCommandLineInformation, unsafe.Pointer(&buffer[0]), size, &size); err != nil {
		return "", err
	}

	return (*windows.NTUnicodeString)(unsafe.Pointer(&buffer[0])).String(), nil
}

// candidates are every process: On checks each one's arguments.
func candidates(string) []int {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snapshot)

	var pids []int

	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		pids = append(pids, int(entry.ProcessID))
	}

	return pids
}

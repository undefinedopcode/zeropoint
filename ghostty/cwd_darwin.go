//go:build ghostty

package ghostty

/*
#include <libproc.h>
#include <string.h>
#include <sys/proc_info.h>

static int gp_cwd(int pid, char *buf, int n) {
	struct proc_vnodepathinfo vpi;
	if (proc_pidinfo(pid, PROC_PIDVNODEPATHINFO, 0, &vpi, sizeof vpi) != (int)sizeof vpi) return 0;
	strlcpy(buf, vpi.pvi_cdir.vip_path, n);
	return 1;
}
*/
import "C"

import "unsafe"

// processCwd is process pid's working directory, from proc_pidinfo; ""
// if it can't be read (another user's process, or gone).
func processCwd(pid int) string {
	buf := make([]byte, C.MAXPATHLEN)
	if C.gp_cwd(C.int(pid), (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf))) == 0 {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buf[0])))
}

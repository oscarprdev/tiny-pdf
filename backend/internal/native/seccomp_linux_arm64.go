package native

const (
	auditArch      = 0xc00000b7
	sysPrlimit64   = 261
	sysMemfdCreate = 279
)

// setns, process_vm_readv, process_vm_writev, kcmp, finit_module, bpf,
// userfaultfd, kexec_file_load, name_to_handle_at, open_by_handle_at
var deniedHere = []uint32{268, 270, 271, 272, 273, 280, 282, 294, 264, 265}

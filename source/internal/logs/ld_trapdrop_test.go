package logs

import (
	"testing"
	"time"

	"logdir/internal/core"
)

// A syslog message sent as a trap (clogMessageGenerated): the fields inside its text and its mnemonic are read as for the same
// message sent as syslog, so a drop rule written for one drops the other too.
func TestDropRulesMatchSyslogInATrap(t *testing.T) {
	text := `trap=clogMessageGenerated clogHistFacility=SELINUX clogHistSeverity=alert clogHistMsgName=VIOLATION clogHistMsgText="Switch 1 R0/0: audispd: type=AVC msg=audit(1796154178.156:156371): avc: denied { read } for pid=24982 comm=\"smand\" name=\"/\" dev=\"dm-1\" ino=2 scontext=system_u:system_r:polaris_smand_t:s0 tcontext=system_u:object_r:mnt_t:s0 tclass=dir permissive=0" clogHistTimestamp=12d2h0m46s uptime=12d2h0m46s`
	trap := core.LdMsg{T: time.Now().UnixMilli(), Host: "192.168.5.1", Prog: trapProg, Fac: 1, Sev: 1, Msg: text, Src: "192.168.5.1", Via: "trap"}
	got := map[string]string{}
	for _, kv := range core.LdFields(&trap) {
		got[kv.Key] = kv.Val
	}
	for k, v := range map[string]string{"type": "AVC", "comm": "smand", "tclass": "dir", "cisco_facility": "SELINUX", "cisco_severity": "1", "cisco_mnemonic": "VIOLATION", "trap": "clogMessageGenerated"} {
		if got[k] != v {
			t.Errorf("field %s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
	s := dropService(t, []core.LogDropCfg{{Name: "type=AVC", Query: "type=AVC"}, {Name: "selinux", Query: "cisco_mnemonic=VIOLATION and cisco_facility=SELINUX"}})
	if r := s.dropRule(&trap); r != "type=AVC" {
		t.Errorf("the trap was dropped by %q, want type=AVC", r)
	}
	other := trap
	other.Msg = `trap=clogMessageGenerated clogHistFacility=SELINUX clogHistSeverity=alert clogHistMsgName=VIOLATION clogHistMsgText="Switch 1 R0/0: audispd: type=USER_LOGIN" uptime=1s`
	if r := s.dropRule(&other); r != "selinux" {
		t.Errorf("by the mnemonic: dropped by %q, want selinux", r)
	}
	link := trap
	link.Msg = `trap=linkDown ifIndex=3 ifDescr=Gi0/1 ifAdminStatus=up ifOperStatus=down uptime=1s`
	if r := s.dropRule(&link); r != "" {
		t.Errorf("a link trap was dropped by %q", r)
	}
	// the trap's own fields win over the same name inside its text
	own := trap
	own.Msg = `trap=clogMessageGenerated clogHistFacility=X clogHistMsgName=Y clogHistMsgText="trap=fake type=AVC" uptime=1s`
	for _, kv := range core.LdFields(&own) {
		if kv.Key == "trap" && kv.Val != "clogMessageGenerated" {
			t.Errorf("trap = %q", kv.Val)
		}
	}
}

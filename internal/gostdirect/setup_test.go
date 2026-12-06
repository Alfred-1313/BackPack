package gostdirect

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os/exec"
	"testing"
)

func TestSetupTokenChoosesOnlyItsOwnGOSTVersion(t *testing.T) {
	for _, tc := range []struct {
		prefix, payload string
		want            int
	}{
		{"bpgost1.", `{"name":"peer","target":8080}`, 3},
		{"bpgost2.", `{"name":"peer","target":8080,"version":1}`, 0},
		{"bpgost2.", `{"name":"peer","target":8080,"version":2}`, 2},
		{"bpgost1.", `{"name":"peer","target":8080,"version":2}`, 0},
		{"bpgost2.", `{"name":"peer","target":8080}`, 0},
	} {
		raw := tc.prefix + base64.StdEncoding.EncodeToString([]byte(tc.payload))
		got, err := ReadTokenInfo(raw)
		if tc.want == 0 {
			if err == nil {
				t.Fatalf("accepted a mismatched GOST setup token: %s %s", tc.prefix, tc.payload)
			}
			continue
		}
		if err != nil || got.Version != tc.want || got.Name != "peer" || got.Target != 8080 {
			t.Fatalf("GOST v%d setup token decoded as %+v: %v", tc.want, got, err)
		}
	}
}

func TestExistingGOSTInstanceIsPreservedBeforeCoreAndPortChecks(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		python, err = exec.LookPath("python")
	}
	if err != nil {
		t.Skip("requires Python for the native setup fixture")
	}
	fixture := `
import base64,json,os,pathlib,sys,tempfile,types
if os.name=='nt':sys.modules['fcntl']=types.SimpleNamespace()
scope={"__name__":"gost_fixture"}
exec(compile(sys.stdin.read(),"setup.py","exec"),scope)
scope['platform'].machine=lambda:'x86_64'
real_path=pathlib.Path
with tempfile.TemporaryDirectory() as temp:
 root=real_path(temp)
 configs=root/'configs';units=root/'units';configs.mkdir();units.mkdir()
 def mapped(value):
  return {'/etc/backpack/gost-direct':configs,'/etc/systemd/system':units}.get(str(value),real_path(value))
 scope['Path']=mapped
 def forbidden(*args,**kwargs):raise AssertionError('Existing instance reached a core or port check')
 scope['socket'].socket=forbidden
 scope['run']=forbidden
 for version in (2,3):
  for kind in ('directory','file','orphan-unit'):
   for join in (False,True):
    name='existing';directory=configs/name;unit=units/('bp-gost-direct-'+name+'.service')
    if kind=='directory':directory.mkdir();(directory/'keep').write_bytes(b'existing configuration')
    elif kind=='file':directory.write_bytes(b'existing configuration')
    else:unit.write_bytes(b'existing unit')
    base=dict(name=name,peer='192.0.2.10',port=443,target=8080,ingress=2444,version=version)
    if join:
     form={'action':'join','token':('bpgost2.' if version==2 else 'bpgost1.')+base64.b64encode(json.dumps(base).encode()).decode()}
    else:form=dict(action='setup',**base)
    try:scope['install'](form)
    except scope['NameConflict'] as e:assert e.name==name
    else:raise AssertionError('Accepted a duplicate name')
    if kind=='directory':assert (directory/'keep').read_bytes()==b'existing configuration';(directory/'keep').unlink();directory.rmdir()
    elif kind=='file':assert directory.read_bytes()==b'existing configuration';directory.unlink()
    else:assert unit.read_bytes()==b'existing unit';unit.unlink()
print('GOST_CONFLICT_PRESERVED_12_CASES')
`
	cmd := exec.Command(python, "-c", fixture)
	cmd.Stdin = bytes.NewBufferString(script)
	if output, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(output, []byte("GOST_CONFLICT_PRESERVED_12_CASES")) {
		t.Fatalf("native conflict guard failed: %v\n%s", err, output)
	}
}

func TestSetupErrorRecognizesOnlyValidatedGOSTNameConflicts(t *testing.T) {
	for _, message := range []string{
		`{"error":"gost_name_exists","name":"DE-Static"}`,
		`{"error":"gost_name_exists","name":"sample_2"}`,
	} {
		var conflict *NameConflictError
		if !errors.As(setupError(message), &conflict) || !instanceName.MatchString(conflict.Name) {
			t.Fatalf("lost the conflict identity: %s", message)
		}
	}
	for _, message := range []string{
		`{"error":"gost_name_exists","name":"../other"}`,
		`{"error":"gost_name_exists","name":"bad\u001b[31m"}`,
		`{"error":"another_error","name":"DE-Static"}`,
		`permission denied`,
	} {
		var conflict *NameConflictError
		if err := setupError(message); errors.As(err, &conflict) || err.Error() != message {
			t.Fatalf("changed an unrelated failure: %s", message)
		}
	}
}

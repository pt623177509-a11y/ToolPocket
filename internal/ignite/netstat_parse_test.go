package ignite

import "testing"

func TestParseNetstatListeners(t *testing.T) {
	out := "\r\n活动连接\r\n\r\n  协议  本地地址          外部地址        状态           PID\r\n" +
		"  TCP    0.0.0.0:8080           0.0.0.0:0              LISTENING       1234\r\n" +
		"  TCP    [::]:8081              [::]:0                 LISTENING       4321\r\n" +
		"  TCP    127.0.0.1:8080         127.0.0.1:54321        ESTABLISHED     1234\r\n" +
		"  TCP    0.0.0.0:18080          0.0.0.0:0              LISTENING       9999\r\n" +
		"  UDP    0.0.0.0:5353           *:*                                    1111\r\n"
	res := parseNetstatListeners(out)
	want := []netstatListener{{port: 8080, pid: 1234}, {port: 8081, pid: 4321}, {port: 18080, pid: 9999}}
	if len(res) != len(want) {
		t.Fatalf("got %+v, want %+v", res, want)
	}
	for i := range want {
		if res[i] != want[i] {
			t.Fatalf("row %d: got %+v, want %+v", i, res[i], want[i])
		}
	}
}

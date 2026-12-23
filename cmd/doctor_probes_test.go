package cmd

import (
	"net"
	"testing"

	"andriiklymiuk/corgi/utils"
)

func TestPrewarmDoctorProbesAnswersEachCheckOnce(t *testing.T) {
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	busyPort := listener.Addr().(*net.TCPAddr).Port

	corgi := &utils.CorgiCompose{
		Required: []utils.Required{
			{Name: "echo", CheckCmd: "echo warmed"},
			{Name: "totally-missing-tool-zzz"},
		},
		Services: []utils.Service{{ServiceName: "api", Port: busyPort}},
	}
	prewarmDoctorProbes(corgi)

	lines, err := probeRequiredCommand("echo warmed")
	if err != nil || len(lines) != 1 || lines[0] != "warmed" {
		t.Errorf("warmed echo: lines %v, err %v", lines, err)
	}
	if _, err := probeRequiredCommand("totally-missing-tool-zzz"); err == nil {
		t.Error("a missing tool must fail the check")
	}
	if !portListeningProbe(busyPort) {
		t.Error("the listening port must read as busy")
	}

	doctorProbes.Lock()
	leftCommands, leftPorts := len(doctorProbes.commands), len(doctorProbes.ports)
	doctorProbes.Unlock()
	if leftCommands != 0 || leftPorts != 0 {
		t.Errorf("each warmed answer is used once, left %d commands and %d ports", leftCommands, leftPorts)
	}

	if lines, err := probeRequiredCommand("echo fresh"); err != nil || len(lines) != 1 || lines[0] != "fresh" {
		t.Errorf("a check that was not warmed runs now: lines %v, err %v", lines, err)
	}
}

func TestDockerRunningProbeUsesTheWarmedAnswerOnce(t *testing.T) {
	running := true
	doctorProbes.Lock()
	doctorProbes.docker = &running
	doctorProbes.Unlock()
	if !dockerRunningProbe() {
		t.Error("want the warmed answer")
	}
	doctorProbes.Lock()
	left := doctorProbes.docker
	doctorProbes.Unlock()
	if left != nil {
		t.Error("the warmed answer must be cleared after one read")
	}
}

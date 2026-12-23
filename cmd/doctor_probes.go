package cmd

import (
	"sync"

	"andriiklymiuk/corgi/utils"
)

type commandProbe struct {
	lines []string
	err   error
}

var doctorProbes struct {
	sync.Mutex
	commands map[string]commandProbe
	docker   *bool
	ports    map[int]bool
}

func requiredCheckCommand(required utils.Required) string {
	if required.CheckCmd != "" {
		return required.CheckCmd
	}
	return required.Name
}

func prewarmDoctorProbes(corgi *utils.CorgiCompose) {
	var wg sync.WaitGroup
	commands := map[string]commandProbe{}
	ports := map[int]bool{}
	var docker *bool
	var mu sync.Mutex

	seen := map[string]bool{}
	for _, required := range utils.ActiveRequired(corgi.Required) {
		command := requiredCheckCommand(required)
		if seen[command] {
			continue
		}
		seen[command] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			lines, err := utils.ProbeCommand(command)
			mu.Lock()
			commands[command] = commandProbe{lines: lines, err: err}
			mu.Unlock()
		}()
	}
	if len(corgi.DatabaseServices) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			running := utils.IsDockerRunning()
			mu.Lock()
			docker = &running
			mu.Unlock()
		}()
	}
	for _, declared := range collectDeclaredPorts(corgi) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			busy := utils.IsPortListening(declared.Port)
			mu.Lock()
			ports[declared.Port] = busy
			mu.Unlock()
		}()
	}
	wg.Wait()

	doctorProbes.Lock()
	doctorProbes.commands, doctorProbes.docker, doctorProbes.ports = commands, docker, ports
	doctorProbes.Unlock()
}

func probeRequiredCommand(command string) ([]string, error) {
	doctorProbes.Lock()
	probe, warmed := doctorProbes.commands[command]
	delete(doctorProbes.commands, command)
	doctorProbes.Unlock()
	if warmed {
		return probe.lines, probe.err
	}
	return utils.ProbeCommand(command)
}

func dockerRunningProbe() bool {
	doctorProbes.Lock()
	warmed := doctorProbes.docker
	doctorProbes.docker = nil
	doctorProbes.Unlock()
	if warmed != nil {
		return *warmed
	}
	return utils.IsDockerRunning()
}

func portListeningProbe(port int) bool {
	doctorProbes.Lock()
	busy, warmed := doctorProbes.ports[port]
	delete(doctorProbes.ports, port)
	doctorProbes.Unlock()
	if warmed {
		return busy
	}
	return utils.IsPortListening(port)
}

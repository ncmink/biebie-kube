package export

import "strings"

// ContainerReason maps Kubernetes state reasons to stable enums for export.
func ContainerReason(reason string) string {
	r := strings.TrimSpace(reason)
	if r == "" {
		return ""
	}
	switch {
	case strings.Contains(strings.ToLower(r), "crashloop"):
		return "crash_loop_backoff"
	case strings.Contains(strings.ToLower(r), "imagepull"):
		return "image_pull_backoff"
	case strings.Contains(strings.ToLower(r), "containercreating"):
		return "container_creating"
	case strings.EqualFold(r, "PodInitializing"):
		return "pod_initializing"
	case strings.EqualFold(r, "CreateContainerConfigError"):
		return "create_container_config_error"
	case strings.EqualFold(r, "CreateContainerError"):
		return "create_container_error"
	case strings.EqualFold(r, "RunContainerError"):
		return "run_container_error"
	case strings.EqualFold(r, "InvalidImageName"):
		return "invalid_image_name"
	case strings.EqualFold(r, "ContainerStatusUnknown"):
		return "container_status_unknown"
	case strings.EqualFold(r, "Evicted"):
		return "evicted"
	case strings.EqualFold(r, "DeadlineExceeded"):
		return "deadline_exceeded"
	case strings.EqualFold(r, "Completed"):
		return "completed"
	case strings.EqualFold(r, "OOMKilled"):
		return "oom_killed"
	case strings.EqualFold(r, "Error"):
		return "error"
	case strings.EqualFold(r, "ContainerCannotRun"):
		return "container_cannot_run"
	case strings.EqualFold(r, "StartError"):
		return "start_error"
	case strings.EqualFold(r, "Unknown"):
		return "unknown"
	default:
		return "other"
	}
}

// EventReason maps event reasons to enums.
func EventReason(reason string) string {
	r := strings.TrimSpace(reason)
	switch r {
	case "FailedScheduling":
		return "failed_scheduling"
	case "FailedCreatePodSandBox", "FailedCreatePodSandbox":
		return "failed_create_pod_sandbox"
	case "FailedMount":
		return "failed_mount"
	default:
		if r == "" {
			return ""
		}
		return "other"
	}
}

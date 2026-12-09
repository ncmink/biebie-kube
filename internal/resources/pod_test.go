package resources

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestContainerInfoPreservesCurrentOOMKilledTermination(t *testing.T) {
	started := metav1.NewTime(time.Unix(100, 0))
	finished := metav1.NewTime(time.Unix(101, 0))
	info := containerInfo(corev1.Container{Name: "api"}, &corev1.ContainerStatus{
		Name: "api",
		State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
			Reason: "OOMKilled", ExitCode: 137, StartedAt: started, FinishedAt: finished,
		}},
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
			Reason: "Error", ExitCode: 1,
		}},
	}, false)

	if info.State != "OOMKilled" || info.LastTerminationReason != "OOMKilled" || info.LastExitCode != 137 {
		t.Fatalf("container info = %+v", info)
	}
	if info.LastStartedAt == nil || info.LastFinishedAt == nil {
		t.Fatalf("termination timestamps missing: %+v", info)
	}
}

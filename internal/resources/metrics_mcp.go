package resources

import (
	"context"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PodMetricSample is one pod's live metrics plus optional spec quantities.
type PodMetricSample struct {
	Namespace  string
	Name       string
	UID        string
	Pending    bool
	SampledAt  time.Time
	WindowSec  int64
	CPUUsed    *int64
	MemUsed    *int64
	CPURequest *int64
	MemRequest *int64
	CPULimit   *int64
	MemLimit   *int64
	Containers []ContainerMetricSample
}

type ContainerMetricSample struct {
	Name    string
	CPUUsed *int64
	MemUsed *int64
}

// PodMetricsForNamespace returns metrics for the named pod or every pod in the namespace when name is empty.
func (s *Service) PodMetricsForNamespace(
	ctx context.Context,
	clusterID, namespace, name string,
	filter func(namespace, podName string) bool,
) ([]PodMetricSample, string, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, "", err
	}
	if client.Metrics == nil {
		return nil, "unavailable", nil
	}

	ctx, cancel := context.WithTimeout(ctx, metricsTimeout)
	defer cancel()

	listOpts := metav1.ListOptions{}
	if name != "" {
		listOpts.FieldSelector = "metadata.name=" + name
	}
	mList, err := client.Metrics.MetricsV1beta1().PodMetricses(namespace).List(ctx, listOpts)
	if err != nil {
		return nil, "unavailable", nil
	}

	podSpecs := map[string]*corev1.Pod{}
	if client.Clientset != nil {
		pods, err := client.Clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
			FieldSelector: listOpts.FieldSelector,
		})
		if err == nil {
			for i := range pods.Items {
				p := &pods.Items[i]
				podSpecs[RowKey(p.Namespace, p.Name)] = p
			}
		}
	}

	out := make([]PodMetricSample, 0, len(mList.Items))
	for _, item := range mList.Items {
		if filter != nil && !filter(item.Namespace, item.Name) {
			continue
		}
		cpu := resource.Quantity{}
		mem := resource.Quantity{}
		containers := make([]ContainerMetricSample, 0, len(item.Containers))
		for _, c := range item.Containers {
			cpu.Add(*c.Usage.Cpu())
			mem.Add(*c.Usage.Memory())
			cm := c.Usage.Cpu().MilliValue()
			mm := c.Usage.Memory().Value()
			containers = append(containers, ContainerMetricSample{
				Name:    c.Name,
				CPUUsed: int64Ptr(cm),
				MemUsed: int64Ptr(mm),
			})
		}
		sample := PodMetricSample{
			Namespace:  item.Namespace,
			Name:       item.Name,
			SampledAt:  item.Timestamp.Time,
			WindowSec:  int64(item.Window.Duration / time.Second),
			CPUUsed:    int64Ptr(cpu.MilliValue()),
			MemUsed:    int64Ptr(mem.Value()),
			Containers: containers,
		}
		if pod := podSpecs[RowKey(item.Namespace, item.Name)]; pod != nil {
			sample.UID = string(pod.UID)
			sample.Pending = pod.Status.Phase == corev1.PodPending
			reqCPU, reqMem, limCPU, limMem := sumPodResources(pod)
			sample.CPURequest = reqCPU
			sample.MemRequest = reqMem
			sample.CPULimit = limCPU
			sample.MemLimit = limMem
		}
		out = append(out, sample)
	}

	if name != "" && len(out) == 0 {
		if pod := podSpecs[RowKey(namespace, name)]; pod != nil && pod.Status.Phase == corev1.PodPending {
			return []PodMetricSample{{
				Namespace: namespace,
				Name:      name,
				UID:       string(pod.UID),
				Pending:   true,
			}}, "pending", nil
		}
	}
	return out, "available", nil
}

func sumPodResources(pod *corev1.Pod) (reqCPU, reqMem, limCPU, limMem *int64) {
	reqC := resource.Quantity{}
	reqM := resource.Quantity{}
	limC := resource.Quantity{}
	limM := resource.Quantity{}
	for _, c := range pod.Spec.Containers {
		if q := c.Resources.Requests.Cpu(); q != nil {
			reqC.Add(*q)
		}
		if q := c.Resources.Requests.Memory(); q != nil {
			reqM.Add(*q)
		}
		if q := c.Resources.Limits.Cpu(); q != nil {
			limC.Add(*q)
		}
		if q := c.Resources.Limits.Memory(); q != nil {
			limM.Add(*q)
		}
	}
	if !reqC.IsZero() {
		v := reqC.MilliValue()
		reqCPU = &v
	}
	if !reqM.IsZero() {
		v := reqM.Value()
		reqMem = &v
	}
	if !limC.IsZero() {
		v := limC.MilliValue()
		limCPU = &v
	}
	if !limM.IsZero() {
		v := limM.Value()
		limMem = &v
	}
	return reqCPU, reqMem, limCPU, limMem
}

func int64Ptr(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}
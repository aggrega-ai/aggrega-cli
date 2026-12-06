// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import "github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"

// Container is one of the containers an Amazon ECS task definition defines,
// as a format's reader reads it for [MainContainer].
type Container struct {
	// Balanced is set where the load balancer of a service running the task
	// definition names the container.
	Balanced bool
	// Essential is set where the container counts as essential: the task
	// definition marks it so or, as Amazon ECS reads it, leaves the field
	// out. A literal false, or a reference import cannot resolve, leaves it
	// unset.
	Essential bool
}

// MainContainer returns the index, among the containers of a task definition
// defining several, of its main container, the one the Amazon ECS Recipes of
// the catalog run: the first a service's load balancer names, else the first
// essential one, else the first; -1 where there is none. Each format's reader
// reads its own source's containers into the list, so the CloudFormation and
// the Terraform importer choose by one rule.
func MainContainer(containers []Container) int {
	if len(containers) == 0 {
		return -1
	}
	for _, pick := range []func(Container) bool{
		func(c Container) bool { return c.Balanced },
		func(c Container) bool { return c.Essential },
	} {
		for i, c := range containers {
			if pick(c) {
				return i
			}
		}
	}
	return 0
}

// ContainerNotCarried returns the resource-not-carried report of the
// container name, which the task definition task defines beside its main
// container main ([MainContainer]); the reader anchors it where the source
// writes the container.
func ContainerNotCarried(task, name, main string) aggrega.Diagnostic {
	return Report(CodeResourceNotCarried, "the task definition "+task+" defines the container "+name+" beside its "+
		"main container "+main+", and the Amazon ECS Recipes of the catalog run one container, the main one — the "+
		"one a service's load balancer names, else the first essential one, else the first — so "+name+" is not "+
		"carried: run it as a component of its own")
}

// MainContainerSays returns what the decision on a task definition, or on the
// service reading it, says of its containers: main, which the instance runs,
// and others, which are not carried.
func MainContainerSays(main string, others []string) string {
	return "its main container is " + main + ", which the instance runs, and " + andList(others) + " are not carried"
}

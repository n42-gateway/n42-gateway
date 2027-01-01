package options

import (
	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

type Framework func(o *frameworkOpt)

func CRDs(crds ...string) Framework {
	return func(o *frameworkOpt) {
		for _, crd := range crds {
			o.CRDPaths = append(o.CRDPaths, "tests/framework/crds/"+crd+".yaml")
		}
	}
}

type OptOverrideCallback = func(opt *config.Options)

// OptOverride callbacks are called in the order they are given, also when
// OptOverride is used more than once.
func OptOverride(optOverride ...OptOverrideCallback) Framework {
	return func(o *frameworkOpt) {
		o.OptOverride = append(o.OptOverride, optOverride...)
	}
}

// ControllerUser runs the controller as an envtest user without any
// permission, see the framework's Grant* helpers. Fixtures still use the
// admin client.
func ControllerUser(name string) Framework {
	return func(o *frameworkOpt) {
		o.ControllerUser = name
	}
}

type frameworkOpt struct {
	CRDPaths       []string
	OptOverride    []OptOverrideCallback
	ControllerUser string
}

func ParseFrameworkOptions(opts ...Framework) (opt frameworkOpt) {
	for _, o := range opts {
		o(&opt)
	}
	return opt
}

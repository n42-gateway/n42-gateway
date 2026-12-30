/*
Copyright 2026 The N42 Gateway Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package haproxy

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

type CheckFunc func(ctx context.Context, cfgDir string) error

type ConfigCheckError struct {
	Output string
}

func (e *ConfigCheckError) Error() string {
	return "haproxy rejected the configuration:\n" + e.Output
}

func RunHAProxyCheck(ctx context.Context, cfgDir string) error {
	out, err := exec.CommandContext(ctx, "haproxy", "-c", "-f", cfgDir).CombinedOutput()
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	// a signal kill has exit code -1 and says nothing about the configuration
	if errors.As(err, &exitErr) && exitErr.ExitCode() > 0 && ctx.Err() == nil {
		return &ConfigCheckError{Output: string(out)}
	}
	return fmt.Errorf("error running haproxy -c: %w: %s", err, out)
}

// only for the webhook: on a controller instance it would overwrite the files of the running haproxy without a reload
func (i *instance) CheckConfig(ctx context.Context, check CheckFunc) error {
	if !i.options.IsWebhook {
		return errors.New("the configuration check runs only in webhook mode")
	}
	if i.config == nil {
		return errors.New("no configuration to check")
	}
	i.config.SyncConfig()
	i.config.Shrink()
	if err := i.writeMapsAndCrtLists(); err != nil {
		return err
	}
	i.config.Backends().FillSourceIPs()
	// a new model does not flag the shards that an earlier check filled
	shards := make([]int, i.options.BackendShards)
	for shard := range shards {
		shards[shard] = shard
	}
	if err := i.writeConfig(shards); err != nil {
		return fmt.Errorf("error writing configuration: %w", err)
	}
	// no IsExternal skip: the webhook checks its own copy of the files
	return check(ctx, i.options.HAProxyCfgDir)
}

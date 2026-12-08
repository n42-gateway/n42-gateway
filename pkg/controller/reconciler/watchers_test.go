/*
Copyright 2026 The HAProxy Ingress Controller Authors.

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

package reconciler

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/event"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

func TestControllerPodUpdatePredicate(t *testing.T) {
	now := &metav1.Time{Time: time.Now()}
	pod := func(ip string, deletion *metav1.Time) *api.Pod {
		return &api.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "ingress", Name: "p2", DeletionTimestamp: deletion},
			Status:     api.PodStatus{PodIP: ip},
		}
	}
	testCases := map[string]struct {
		old, new *api.Pod
		exp      bool
	}{
		"no-change":         {old: pod("10.0.0.1", nil), new: pod("10.0.0.1", nil), exp: false},
		"pod-ip-changed":    {old: pod("", nil), new: pod("10.0.0.1", nil), exp: true},
		"start-terminating": {old: pod("10.0.0.1", nil), new: pod("10.0.0.1", now), exp: true},
	}
	w := &watchers{cfg: &config.Config{ControllerPod: types.NamespacedName{Namespace: "ingress", Name: "p1"}}}
	var podHandler *hdlr
	for _, h := range w.handlersCore() {
		if _, ok := h.typ.(*api.Pod); ok {
			podHandler = h
		}
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.exp, podHandler.pr[0].Update(event.UpdateEvent{ObjectOld: test.old, ObjectNew: test.new}))
		})
	}
}

func TestReloadConfigMapMounted(t *testing.T) {
	const (
		cmFile = "allow.lst"
		v1     = "10.0.0.0/8\n"
		v2     = "10.0.0.0/8\n192.168.0.0/16\n"
		v3     = "192.168.0.0/16\n"
	)
	cm := func(content string) *api.ConfigMap {
		return &api.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: "ingress", Name: "lists"},
			Data:       map[string]string{cmFile: content},
		}
	}
	mount := func(t *testing.T, dir, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, cmFile), []byte(content), 0644))
	}
	// setup creates the watchers of a controller whose ingress/lists
	// ConfigMap is mounted in dir, or not mounted at all if dir is empty.
	setup := func(t *testing.T, dir string) (*watchers, *hdlr) {
		cfg := &config.Config{ReloadConfigMaps: map[string]string{"ingress/lists": dir}}
		w := createWatchers(t.Context(), cfg, nil)
		for _, h := range w.handlersCore() {
			if _, ok := h.typ.(*api.ConfigMap); ok {
				return w, h
			}
		}
		require.FailNow(t, "configmap handler not found")
		return nil, nil
	}

	t.Run("reload on the event without a mount dir", func(t *testing.T) {
		w, h := setup(t, "")
		h.upd(cm(v1), cm(v2))
		assert.True(t, w.ch.NeedReload)
	})

	t.Run("reload on the event if the mounted files are in sync", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)
		h.add(cm(v1))
		assert.True(t, w.ch.NeedReload)
		assert.False(t, w.checkPendingMounts(time.Now()))
	})

	t.Run("wait for the mounted files", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)

		h.upd(cm(v1), cm(v2))
		assert.False(t, w.ch.NeedReload, "reload asked before the mounted files were updated")
		assert.False(t, w.checkPendingMounts(time.Now()), "reload asked before the mounted files were updated")
		assert.False(t, w.ch.NeedReload, "reload asked before the mounted files were updated")

		mount(t, dir, v2)
		assert.True(t, w.checkPendingMounts(time.Now()), "reload not asked after the mounted files were updated")
		assert.True(t, w.ch.NeedReload, "reload not asked after the mounted files were updated")

		// the reconciliation consumed the changes, nothing else should be asked
		w.getChangedObjects()
		assert.False(t, w.checkPendingMounts(time.Now()))
		assert.False(t, w.ch.NeedReload)
	})

	t.Run("wait for the content of the latest update", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)

		h.upd(cm(v1), cm(v2))
		h.upd(cm(v2), cm(v3))
		mount(t, dir, v2)
		assert.False(t, w.checkPendingMounts(time.Now()), "reload asked with an outdated content")
		assert.False(t, w.ch.NeedReload, "reload asked with an outdated content")

		mount(t, dir, v3)
		assert.True(t, w.checkPendingMounts(time.Now()))
		assert.True(t, w.ch.NeedReload)
	})

	t.Run("stop waiting if the update is reverted", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)

		h.upd(cm(v1), cm(v2))
		h.upd(cm(v2), cm(v1))
		assert.True(t, w.ch.NeedReload)

		w.getChangedObjects()
		assert.False(t, w.checkPendingMounts(time.Now().Add(mountCheckTimeout)))
		assert.False(t, w.ch.NeedReload)
	})

	t.Run("reload anyway after the timeout", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)

		start := time.Now()
		h.upd(cm(v1), cm(v2))
		assert.False(t, w.checkPendingMounts(start.Add(mountCheckTimeout-time.Second)))
		assert.False(t, w.ch.NeedReload)

		assert.True(t, w.checkPendingMounts(time.Now().Add(mountCheckTimeout)))
		assert.True(t, w.ch.NeedReload)

		// gave up, the files being updated later should not ask for another reload
		w.getChangedObjects()
		mount(t, dir, v2)
		assert.False(t, w.checkPendingMounts(time.Now().Add(mountCheckTimeout)))
		assert.False(t, w.ch.NeedReload)
	})

	t.Run("new updates do not postpone the timeout", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)

		h.upd(cm(v1), cm(v2))
		w.pending["ingress/lists"].since = time.Now().Add(-mountCheckTimeout)
		h.upd(cm(v2), cm(v3))
		assert.True(t, w.checkPendingMounts(time.Now()))
		assert.True(t, w.ch.NeedReload)
	})

	t.Run("stop waiting if the configmap is deleted", func(t *testing.T) {
		dir := t.TempDir()
		mount(t, dir, v1)
		w, h := setup(t, dir)

		h.upd(cm(v1), cm(v2))
		h.del(cm(v2))
		assert.False(t, w.checkPendingMounts(time.Now().Add(mountCheckTimeout)))
		assert.False(t, w.ch.NeedReload)
	})
}

func TestConfigMapMounted(t *testing.T) {
	testCases := map[string]struct {
		mounted map[string]string
		data    map[string]string
		binary  map[string][]byte
		exp     bool
	}{
		"empty-configmap": {
			mounted: map[string]string{"other": "a"},
			exp:     true,
		},
		"same-content": {
			mounted: map[string]string{"k1": "a\n", "k2": "b\n"},
			data:    map[string]string{"k1": "a\n", "k2": "b\n"},
			exp:     true,
		},
		"changed-content": {
			mounted: map[string]string{"k1": "a\n", "k2": "b\n"},
			data:    map[string]string{"k1": "a\n", "k2": "c\n"},
			exp:     false,
		},
		"new-key": {
			mounted: map[string]string{"k1": "a\n"},
			data:    map[string]string{"k1": "a\n", "k2": "b\n"},
			exp:     false,
		},
		"removed-key": {
			mounted: map[string]string{"k1": "a\n", "k2": "b\n"},
			data:    map[string]string{"k1": "a\n"},
			exp:     true,
		},
		"same-binary-content": {
			mounted: map[string]string{"k1": "a\n", "bin": "\x00\x01"},
			data:    map[string]string{"k1": "a\n"},
			binary:  map[string][]byte{"bin": {0, 1}},
			exp:     true,
		},
		"changed-binary-content": {
			mounted: map[string]string{"k1": "a\n", "bin": "\x00\x01"},
			data:    map[string]string{"k1": "a\n"},
			binary:  map[string][]byte{"bin": {0, 2}},
			exp:     false,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, content := range test.mounted {
				require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(content), 0644))
			}
			cm := &api.ConfigMap{Data: test.data, BinaryData: test.binary}
			assert.Equal(t, test.exp, configMapMounted(dir, cm))
		})
	}

	t.Run("missing-dir", func(t *testing.T) {
		cm := &api.ConfigMap{Data: map[string]string{"k1": "a\n"}}
		assert.False(t, configMapMounted(filepath.Join(t.TempDir(), "missing"), cm))
	})

	// the kubelet projects the keys as symlinks to the files of a hidden dir,
	// which is atomically replaced on updates.
	t.Run("kubelet-volume-layout", func(t *testing.T) {
		dir := t.TempDir()
		project := func(version, content string) {
			require.NoError(t, os.Mkdir(filepath.Join(dir, version), 0755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, version, "k1"), []byte(content), 0644))
			require.NoError(t, os.Symlink(version, filepath.Join(dir, "..data_tmp")))
			require.NoError(t, os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")))
		}
		project("..v1", "a\n")
		require.NoError(t, os.Symlink(filepath.Join("..data", "k1"), filepath.Join(dir, "k1")))
		cm := &api.ConfigMap{Data: map[string]string{"k1": "b\n"}}
		assert.False(t, configMapMounted(dir, cm))
		project("..v2", "b\n")
		assert.True(t, configMapMounted(dir, cm))
	})
}

func TestWaitsForMounts(t *testing.T) {
	testCases := map[string]struct {
		reload map[string]string
		exp    bool
	}{
		"no-configmap": {
			exp: false,
		},
		"configmap-without-dir": {
			reload: map[string]string{"ingress/lists": ""},
			exp:    false,
		},
		"configmap-with-dir": {
			reload: map[string]string{"ingress/other": "", "ingress/lists": "/etc/haproxy/lists"},
			exp:    true,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			w := &watchers{cfg: &config.Config{ReloadConfigMaps: test.reload}}
			assert.Equal(t, test.exp, w.waitsForMounts())
		})
	}
}

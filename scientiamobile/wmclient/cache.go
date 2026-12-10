/*
Copyright 2019 ScientiaMobile Inc. http://www.scientiamobile.com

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

package wmclient

import (
	"sync"

	"github.com/golang/groupcache/lru"
)

// lruCache is an LRU cache of device data, safe for concurrent use.
// A maxEntries value of 0 means no limit.
type lruCache struct {
	mu    sync.Mutex
	cache *lru.Cache
}

func newLRUCache(maxEntries int) *lruCache {
	return &lruCache{cache: lru.New(maxEntries)}
}

func (l *lruCache) get(key string) (*JSONDeviceData, bool) {
	l.mu.Lock()
	value, ok := l.cache.Get(key)
	l.mu.Unlock()
	if !ok {
		return nil, false
	}
	return value.(*JSONDeviceData), true
}

func (l *lruCache) add(key string, data *JSONDeviceData) {
	l.mu.Lock()
	l.cache.Add(key, data)
	l.mu.Unlock()
}

func (l *lruCache) len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cache.Len()
}

func (l *lruCache) clear() {
	l.mu.Lock()
	l.cache.Clear()
	l.mu.Unlock()
}

package service

import (
	"log"
	"sync"
	"time"

	"mikvoc/internal/core"
	"mikvoc/internal/routeros"
)

type Pool struct {
	mu        sync.RWMutex
	clients   map[int]*routeros.Client
	revisions map[int]uint64
	epoch     uint64
	users     *userCache

	keepAliveStop chan struct{}
	keepAliveOnce sync.Once
}

func NewPool() *Pool {
	return &Pool{
		clients:   make(map[int]*routeros.Client),
		revisions: make(map[int]uint64),
		users:     newUserCache(),
	}
}

func (p *Pool) Connect(rt *core.Router) error {
	port := rt.Port
	if port == "" {
		port = "8728"
	}

	p.mu.Lock()
	p.revisions[rt.ID]++
	revision := p.revisions[rt.ID]
	epoch := p.epoch
	p.mu.Unlock()

	cl := routeros.NewClient(rt.IP, port)
	if err := cl.Connect(rt.Username, rt.Password); err != nil {
		return err
	}

	if !p.installClient(rt.ID, revision, epoch, cl) {
		cl.Close()
	}
	return nil
}

func (p *Pool) installClient(id int, revision, epoch uint64, cl *routeros.Client) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.epoch != epoch || p.revisions[id] != revision {
		return false
	}
	if existing := p.clients[id]; existing != nil && existing != cl {
		existing.Close()
	}
	p.clients[id] = cl
	return true
}

func (p *Pool) Disconnect(id int) {
	if id == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revisions[id]++
	if cl, ok := p.clients[id]; ok && cl != nil {
		cl.Close()
		delete(p.clients, id)
	}
	if p.users != nil {
		p.users.invalidate(id)
	}
}

func (p *Pool) Client(id int) *routeros.Client {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.clients[id]
}

func (p *Pool) IsConnected(id int) bool {
	cl := p.Client(id)
	return cl != nil && cl.IsConnected()
}

func (p *Pool) ConnectedCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	count := 0
	for _, cl := range p.clients {
		if cl != nil && cl.IsConnected() {
			count++
		}
	}
	return count
}

func (p *Pool) ConnectAll(routers []core.Router) {
	sem := make(chan struct{}, 10)
	for i := range routers {
		go func(rt core.Router) {
			sem <- struct{}{}
			defer func() { <-sem }()
			if err := p.Connect(&rt); err != nil {
				log.Printf("[warn] Router %s: %v", rt.IP, err)
			} else {
				log.Printf("[info] Connected: %s (%s)", rt.Name, rt.IP)
			}
		}(routers[i])
	}
}

func (p *Pool) RequireClient(id int) (*routeros.Client, error) {
	if id == 0 || !p.IsConnected(id) {
		return nil, core.ErrNotConnected
	}
	cl := p.Client(id)
	if cl == nil || !cl.IsConnected() {
		return nil, core.ErrNotConnected
	}
	return cl, nil
}

func (p *Pool) CloseAll() {
	if p == nil {
		return
	}
	p.Clear()
}

func (p *Pool) Clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.epoch++
	for id, cl := range p.clients {
		if cl != nil {
			cl.Close()
		}
		delete(p.clients, id)
	}
	if p.users != nil {
		p.users.clear()
	}
}

func (p *Pool) GetUsersCached(routerID int, profile string) ([]routeros.HotspotUser, error) {
	if profile == "" && p.users != nil {
		if users, ok := p.users.get(routerID); ok {
			return users, nil
		}
	}
	cl, err := p.RequireClient(routerID)
	if err != nil {
		return nil, err
	}
	users, err := cl.GetUsers(profile)
	if err != nil {
		return nil, err
	}
	if profile == "" && p.users != nil {
		p.users.set(routerID, users)
	}
	return users, nil
}

func (p *Pool) GetUserByID(routerID int, id string) (routeros.HotspotUser, bool) {
	if p == nil || p.users == nil || routerID == 0 || id == "" {
		return routeros.HotspotUser{}, false
	}
	return p.users.getByID(routerID, id)
}

func (p *Pool) GetUserByName(routerID int, name string) (routeros.HotspotUser, bool) {
	if p == nil || p.users == nil || routerID == 0 || name == "" {
		return routeros.HotspotUser{}, false
	}
	return p.users.getByName(routerID, name)
}

func (p *Pool) InvalidateUsers(routerID int) {
	if p == nil || p.users == nil || routerID == 0 {
		return
	}
	p.users.invalidate(routerID)
}

func (p *Pool) StartKeepAlive(interval time.Duration) {
	if p == nil {
		return
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}
	p.keepAliveOnce.Do(func() {
		p.keepAliveStop = make(chan struct{})
		go p.keepAliveLoop(interval)
	})
}

func (p *Pool) StopKeepAlive() {
	if p == nil || p.keepAliveStop == nil {
		return
	}
	select {
	case <-p.keepAliveStop:
	default:
		close(p.keepAliveStop)
	}
}

func (p *Pool) keepAliveLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-p.keepAliveStop:
			return
		case <-ticker.C:
			p.pingAll()
		}
	}
}

func (p *Pool) pingAll() {
	p.mu.RLock()
	ids := make([]int, 0, len(p.clients))
	for id := range p.clients {
		ids = append(ids, id)
	}
	p.mu.RUnlock()

	for _, id := range ids {
		p.mu.RLock()
		cl := p.clients[id]
		p.mu.RUnlock()
		if cl == nil || !cl.IsConnected() {
			p.mu.Lock()
			if cur, ok := p.clients[id]; ok && cur == cl {
				delete(p.clients, id)
			}
			p.mu.Unlock()
			if p.users != nil {
				p.users.invalidate(id)
			}
			continue
		}
		if _, err := cl.Run("/system/identity/print"); err != nil {
			log.Printf("[keepalive] router %d ping failed: %v", id, err)
			p.mu.Lock()
			if cur, ok := p.clients[id]; ok && cur == cl {
				cl.Close()
				delete(p.clients, id)
			}
			p.mu.Unlock()
			if p.users != nil {
				p.users.invalidate(id)
			}
		}
	}
}

package api

import "sync"

// Hub distribui avisos de mudança para as telas abertas.
type Hub struct {
	mu     sync.Mutex
	subs   map[chan string]struct{}
	max    int
	closed bool
}

func NewHub(max int) *Hub { return &Hub{subs: map[chan string]struct{}{}, max: max} }

// Subscribe devolve ok=false quando o limite foi atingido ou o hub fechou.
func (h *Hub) Subscribe() (ch chan string, cancel func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.subs) >= h.max {
		return nil, nil, false
	}
	ch = make(chan string, 16)
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.drop(ch)
	}, true
}

// Publish nunca espera um cliente lento: ele é desconectado, o navegador
// reconecta sozinho e busca o estado atual.
func (h *Hub) Publish(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- msg:
		default:
			h.drop(ch)
		}
	}
}

// DropAll desconecta todos; quem reconectar busca o estado atual.
func (h *Hub) DropAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		h.drop(ch)
	}
}

func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.DropAll()
}

func (h *Hub) drop(ch chan string) {
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}

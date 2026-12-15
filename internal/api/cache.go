package api

import (
	"context"
	"sync"
	"time"
)

// cache guarda respostas da SPTrans por um tempo e junta pedidos iguais que
// chegam ao mesmo tempo: dez pessoas abrindo a mesma parada geram uma
// chamada só à SPTrans, não dez.
type cache[K comparable, V any] struct {
	validade     time.Duration // quanto um valor bom fica guardado
	validadeErro time.Duration // quanto um erro fica guardado (evita martelar a API)
	prazo        time.Duration // quanto buscar pode demorar

	mu       sync.Mutex
	entradas map[K]entrada[V]
	emCurso  map[K]*pedido[V]
	agora    func() time.Time
}

type entrada[V any] struct {
	valor V
	err   error
	ate   time.Time
}

type pedido[V any] struct {
	pronto chan struct{}
	valor  V
	err    error
}

// limiteEntradas: acima disso, as entradas vencidas são jogadas fora.
const limiteEntradas = 5000

func novoCache[K comparable, V any](validade, validadeErro time.Duration) *cache[K, V] {
	return &cache[K, V]{
		validade:     validade,
		validadeErro: validadeErro,
		prazo:        20 * time.Second,
		entradas:     make(map[K]entrada[V]),
		emCurso:      make(map[K]*pedido[V]),
		agora:        time.Now,
	}
}

// pegar devolve o valor guardado ou chama buscar. buscar roda fora da trava e
// com um contexto próprio: se quem pediu primeiro desistir, os outros que
// esperam a mesma chave não perdem a resposta.
func (c *cache[K, V]) pegar(ctx context.Context, chave K, buscar func(context.Context) (V, error)) (V, error) {
	c.mu.Lock()
	if e, ok := c.entradas[chave]; ok && c.agora().Before(e.ate) {
		c.mu.Unlock()
		return e.valor, e.err
	}
	p, ok := c.emCurso[chave]
	if !ok {
		p = &pedido[V]{pronto: make(chan struct{})}
		c.emCurso[chave] = p
		go c.executar(chave, p, buscar)
	}
	c.mu.Unlock()

	select {
	case <-p.pronto:
		return p.valor, p.err
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	}
}

func (c *cache[K, V]) executar(chave K, p *pedido[V], buscar func(context.Context) (V, error)) {
	ctx, cancel := context.WithTimeout(context.Background(), c.prazo)
	defer cancel()
	p.valor, p.err = buscar(ctx)

	validade := c.validade
	if p.err != nil {
		validade = c.validadeErro
	}
	c.mu.Lock()
	if len(c.entradas) >= limiteEntradas {
		agora := c.agora()
		for k, e := range c.entradas {
			if !agora.Before(e.ate) {
				delete(c.entradas, k)
			}
		}
	}
	c.entradas[chave] = entrada[V]{valor: p.valor, err: p.err, ate: c.agora().Add(validade)}
	delete(c.emCurso, chave)
	c.mu.Unlock()
	close(p.pronto)
}

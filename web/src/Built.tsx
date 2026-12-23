const REPO = "https://github.com/gabrielmatiolli/agendamento-go";

export function Built() {
  return (
    <section className="built" aria-labelledby="built-title">
      <div className="wrap built-grid">
        <div className="built-text">
          <h2 id="built-title">Como foi feito</h2>
          <p>Go no servidor, React na tela e PostgreSQL como árbitro dos horários.</p>
          <dl>
            <div>
              <dt>Dois pedidos, um horário</dt>
              <dd>
                O banco recusa sozinho dois horários que se cruzam. Uma trava por profissional põe os pedidos em fila.
              </dd>
            </div>
            <div>
              <dt>A tela muda sozinha</dt>
              <dd>
                Quando alguém reserva, o PostgreSQL avisa o servidor, que repassa o aviso para todas as telas abertas.
              </dd>
            </div>
            <div>
              <dt>Um programa só</dt>
              <dd>O executável em Go já leva o site dentro. A imagem publicada tem cerca de 17 MB.</dd>
            </div>
          </dl>
          <a className="secondary" href={REPO}>
            Ver o código no GitHub
          </a>
        </div>
        <figure className="rule">
          <pre>
            <code>{`EXCLUDE USING gist (
  professional_id WITH =,
  during WITH &&
)
WHERE (cancelled_at IS NULL)`}</code>
          </pre>
          <figcaption>
            Para o mesmo profissional, dois intervalos ativos não podem se cruzar. Quem chega depois recebe um aviso para
            escolher outro horário.
          </figcaption>
        </figure>
      </div>
    </section>
  );
}

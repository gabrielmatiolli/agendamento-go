import { useEffect, useRef, type RefObject } from "react";

/** Peso do prumo. A ponta fica no ponto (18, 58) do desenho. */
export function Bob({ className }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 36 58" width="36" height="58" aria-hidden="true">
      <path d="M15 0h6v8h-6z" fill="#fff" />
      <path d="M4 8h28v14L18 58 4 22z" fill="#ffd34e" />
      <path d="M18 8h14v14L18 58z" fill="#f0b400" />
    </svg>
  );
}

/**
 * Fio que desce do topo de stage até o elemento marcado com data-plumb.
 * A posição muda a cada quadro, por isso vai direto ao DOM, sem passar pelo React.
 */
export function Plumb({ stage, target }: { stage: RefObject<HTMLElement | null>; target: string | undefined }) {
  const swing = useRef<HTMLDivElement>(null);
  const line = useRef<HTMLDivElement>(null);
  const bob = useRef<HTMLDivElement>(null);
  const motion = useRef({ length: 0, speed: 0, offset: 0, offsetSpeed: 0, placed: false });

  useEffect(() => {
    const root = stage.current;
    if (!root) return;
    const m = motion.current;
    const still = matchMedia("(prefers-reduced-motion: reduce)");
    let goal = m.length;
    let frame = 0;
    let last = 0;

    function draw() {
      // Um último quadro pode chegar depois que a página trocou de tela.
      if (!swing.current || !line.current || !bob.current) return;
      const length = Math.max(m.length, 1);
      swing.current.style.transform = `rotate(${Math.atan2(-m.offset, length)}rad)`;
      line.current.style.transform = `scaleY(${Math.max(length - 57, 0)})`;
      bob.current.style.transform = `translateY(${length - 58}px)`;
    }

    function step(now: number) {
      if (!swing.current) return;
      // Passos fixos deixam o balanço igual em telas de 60 e de 120 Hz.
      let left = Math.min((now - last) / 1000, 0.05);
      last = now;
      while (left > 0) {
        const dt = Math.min(left, 1 / 240);
        m.speed += (-70 * (m.length - goal) - 14 * m.speed) * dt;
        m.length += m.speed * dt;
        m.offsetSpeed += (-22 * m.offset - 1.7 * m.offsetSpeed) * dt;
        m.offset += m.offsetSpeed * dt;
        left -= dt;
      }
      const resting =
        Math.abs(m.length - goal) < 0.3 &&
        Math.abs(m.speed) < 2 &&
        Math.abs(m.offset) < 0.3 &&
        Math.abs(m.offsetSpeed) < 1.5;
      if (resting) {
        Object.assign(m, { length: goal, speed: 0, offset: 0, offsetSpeed: 0 });
        frame = 0;
      } else {
        frame = requestAnimationFrame(step);
      }
      draw();
    }

    function aim(animate: boolean) {
      const mark = root!.querySelector<HTMLElement>("[data-plumb]");
      const ruler = root!.querySelector<HTMLElement>("[data-ruler]");
      if (!ruler || !swing.current) return;
      const box = root!.getBoundingClientRect();
      const lane = ruler.getBoundingClientRect();
      swing.current.style.left = `${lane.right - box.left - 36}px`;
      const at = mark?.getBoundingClientRect();
      const next = at ? at.top + at.height / 2 - box.top : lane.top - box.top + 20;
      const distance = next - m.length;
      goal = next;
      if (still.matches || (!animate && m.placed)) {
        cancelAnimationFrame(frame);
        frame = 0;
        Object.assign(m, { length: goal, speed: 0, offset: 0, offsetSpeed: 0, placed: true });
        draw();
        return;
      }
      m.placed = true;
      if (Math.abs(distance) > 1) {
        m.offsetSpeed += Math.sign(distance) * Math.min(95, 45 + Math.abs(distance) * 0.2);
      }
      if (!frame) {
        last = performance.now();
        frame = requestAnimationFrame(step);
      }
    }

    aim(true);
    let height = root.offsetHeight;
    let width = root.offsetWidth;
    const observer = new ResizeObserver(() => {
      if (root.offsetHeight === height && root.offsetWidth === width) return;
      height = root.offsetHeight;
      width = root.offsetWidth;
      // Só reposiciona de uma vez se o fio já estava parado.
      aim(frame !== 0);
    });
    observer.observe(root);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, [stage, target]);

  return (
    <div ref={swing} className="plumb" aria-hidden="true">
      <div ref={line} className="plumb-line" />
      <div ref={bob} className="plumb-bob">
        <Bob />
      </div>
    </div>
  );
}

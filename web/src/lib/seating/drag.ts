/** What the pointer carries, and where it can put it down. */
export interface DragOptions {
	/** Called when the pointer is let go over a [data-drop], with its value. */
	drop: (target: string) => void;
	start?: () => void;
	end?: () => void;
	label: () => string;
	disabled?: boolean;
}

const distance = 6;
const holdFor = 350;

/**
 * Lets people be dragged to a table: at once with a mouse, after a moment with a
 * finger, so that a finger can still scroll. It is a shortcut. Whoever uses a
 * keyboard or a screen reader selects somebody and presses "Seat here".
 */
export function draggable(node: HTMLElement, options: DragOptions) {
	let current = options;
	let from: { x: number; y: number } | null = null;
	let ghost: HTMLElement | null = null;
	let over: Element | null = null;
	let hold: ReturnType<typeof setTimeout> | undefined;
	let frame = 0;
	let at = { x: 0, y: 0 };

	function begin() {
		ghost = document.createElement('div');
		ghost.className =
			'fixed left-0 top-0 z-[60] pointer-events-none rounded-full bg-primary px-3 py-1.5 text-sm font-medium text-white shadow-lg';
		ghost.textContent = current.label();
		document.body.append(ghost);
		document.body.style.userSelect = 'none';
		navigator.vibrate?.(10);
		current.start?.();
		follow();
		scroll();
	}

	function follow() {
		if (!ghost) return;
		ghost.style.transform = `translate(${at.x + 10}px, ${at.y - 44}px)`;
		const target = document.elementFromPoint(at.x, at.y)?.closest('[data-drop]') ?? null;
		if (target !== over) {
			over?.removeAttribute('data-over');
			target?.setAttribute('data-over', '');
			over = target;
		}
	}

	// Near the upper or lower edge the page moves along.
	function scroll() {
		if (!ghost) return;
		const edge = 90;
		const by = at.y < edge ? at.y - edge : at.y > innerHeight - edge ? at.y - innerHeight + edge : 0;
		if (by) {
			window.scrollBy(0, by / 6);
			follow();
		}
		frame = requestAnimationFrame(scroll);
	}

	function stop(dropped: boolean) {
		clearTimeout(hold);
		cancelAnimationFrame(frame);
		window.removeEventListener('pointermove', move);
		window.removeEventListener('pointerup', up);
		window.removeEventListener('pointercancel', cancel);
		window.removeEventListener('keydown', key);
		const target = over?.getAttribute('data-drop');
		const dragged = !!ghost;
		over?.removeAttribute('data-over');
		ghost?.remove();
		ghost = over = from = null;
		document.body.style.userSelect = '';
		if (!dragged) return;
		// The click that follows is part of the drag, not a tap.
		const swallow = (e: Event) => (e.stopPropagation(), e.preventDefault());
		window.addEventListener('click', swallow, { capture: true, once: true });
		setTimeout(() => window.removeEventListener('click', swallow, { capture: true }), 50);
		if (dropped && target != null) current.drop(target);
		current.end?.();
	}

	function move(e: PointerEvent) {
		at = { x: e.clientX, y: e.clientY };
		if (ghost) return follow();
		if (!from || Math.hypot(at.x - from.x, at.y - from.y) < distance) return;
		if (e.pointerType === 'mouse') begin();
		else stop(false); // The finger scrolls.
	}
	const up = () => stop(true);
	const cancel = () => stop(false);
	const key = (e: KeyboardEvent) => e.key === 'Escape' && stop(false);

	function down(e: PointerEvent) {
		if (current.disabled || e.button !== 0 || from) return;
		from = at = { x: e.clientX, y: e.clientY };
		window.addEventListener('pointermove', move);
		window.addEventListener('pointerup', up);
		window.addEventListener('pointercancel', cancel);
		window.addEventListener('keydown', key);
		if (e.pointerType !== 'mouse') hold = setTimeout(begin, holdFor);
	}
	// Once somebody is picked up, the finger no longer scrolls.
	const touch = (e: TouchEvent) => ghost && e.preventDefault();
	const menu = (e: Event) => (ghost || from) && e.preventDefault();

	node.addEventListener('pointerdown', down);
	node.addEventListener('touchmove', touch, { passive: false });
	node.addEventListener('contextmenu', menu);
	return {
		update(next: DragOptions) {
			current = next;
		},
		destroy() {
			stop(false);
			node.removeEventListener('pointerdown', down);
			node.removeEventListener('touchmove', touch);
			node.removeEventListener('contextmenu', menu);
		}
	};
}

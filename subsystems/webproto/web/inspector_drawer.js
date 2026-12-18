import { el, clear } from './dom_helpers.js';
import { SpecInspectorPanel } from './spec_inspector_panel.js';

export class InspectorDrawer {
  #specs;
  #panel;
  #container;
  #open;
  #selectedId;
  #hoveredEl;
  #boundMouseOver;
  #boundMouseOut;
  #boundClick;

  constructor(specRegistry, _controlFlow, notify) {
    this.#specs = specRegistry;
    this.#panel = new SpecInspectorPanel(specRegistry, notify, (id) => this.select(id));
    this.#container = null;
    this.#open = false;
    this.#selectedId = 'surface.today';
    this.#hoveredEl = null;
    this.#boundMouseOver = (ev) => this.#onPointerOver(ev);
    this.#boundMouseOut = (ev) => this.#onPointerOut(ev);
    this.#boundClick = (ev) => this.#onInspectClick(ev);
  }

  mount(container) {
    this.#container = container;
    this.render();
  }

  isOpen() {
    return this.#open;
  }

  toggle() {
    this.setOpen(!this.#open);
  }

  setOpen(open) {
    this.#open = Boolean(open);
    document.body.classList.toggle('inspect-mode', this.#open);
    if (this.#open) {
      document.addEventListener('mouseover', this.#boundMouseOver, true);
      document.addEventListener('mouseout', this.#boundMouseOut, true);
      document.addEventListener('click', this.#boundClick, true);
    } else {
      document.removeEventListener('mouseover', this.#boundMouseOver, true);
      document.removeEventListener('mouseout', this.#boundMouseOut, true);
      document.removeEventListener('click', this.#boundClick, true);
      this.#clearHighlights();
    }
    this.render();
  }

  select(id) {
    if (!id) return;
    this.#selectedId = id;
    if (!this.#open) {
      this.setOpen(true);
    } else {
      this.render();
    }
    this.#highlightSelected();
  }

  render() {
    if (!this.#container) return;
    clear(this.#container);
    if (!this.#open) {
      this.#container.style.display = 'none';
      return;
    }
    this.#container.style.display = '';

    const activeId = this.#specs.find(this.#selectedId) ? this.#selectedId : 'shell.workspace';
    const dock = el('aside', { className: 'inspector-dock', dataset: { specId: 'surface.inspector' } }, [
      el('div', { className: 'inspector-dock-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('strong', { text: 'Component Inspector' }),
          el('span', { className: 'pill purple', text: 'Click any element' }),
        ]),
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Close',
          onClick: () => this.setOpen(false),
        }),
      ]),
      this.#panel.render(activeId, () => this.render()),
    ]);

    this.#container.appendChild(dock);
    this.#highlightSelected();
  }

  #onPointerOver(ev) {
    const target = ev.target?.closest?.('[data-spec-id]');
    if (!target || target.closest('.inspector-dock')) return;
    if (this.#hoveredEl && this.#hoveredEl !== target) {
      this.#hoveredEl.classList.remove('inspect-hover');
    }
    this.#hoveredEl = target;
    this.#hoveredEl.classList.add('inspect-hover');
  }

  #onPointerOut(ev) {
    const target = ev.target?.closest?.('[data-spec-id]');
    if (target && target === this.#hoveredEl) {
      target.classList.remove('inspect-hover');
      this.#hoveredEl = null;
    }
  }

  #onInspectClick(ev) {
    const target = ev.target?.closest?.('[data-spec-id]');
    if (!target || target.closest('.inspector-dock') || target.closest('.topbar')) return;
    ev.preventDefault();
    ev.stopPropagation();
    const specId = target.dataset.specId;
    if (specId) {
      this.select(specId);
    }
  }

  #highlightSelected() {
    document.querySelectorAll('.inspect-selected').forEach((n) => n.classList.remove('inspect-selected'));
    if (!this.#open || !this.#selectedId) return;
    document.querySelectorAll(`[data-spec-id="${CSS.escape(this.#selectedId)}"]`).forEach((n) => {
      if (!n.closest('.inspector-dock')) n.classList.add('inspect-selected');
    });
  }

  #clearHighlights() {
    document.querySelectorAll('.inspect-hover, .inspect-selected').forEach((n) => {
      n.classList.remove('inspect-hover', 'inspect-selected');
    });
    this.#hoveredEl = null;
  }
}

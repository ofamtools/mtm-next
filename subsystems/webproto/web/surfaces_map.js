import { el, clear } from './dom_helpers.js';

const LAYERS = [
  { id: 'L0', title: 'L0 — Shell' },
  { id: 'L1', title: 'L1 — Surfaces' },
  { id: 'L2', title: 'L2 — Regions & Bars' },
  { id: 'L3', title: 'L3 — Components' },
  { id: 'L4', title: 'L4 — Controls & Actions' },
];

export class LayeredMapSurface {
  #specs;
  #notify;
  #onInspect;
  #container;
  #layerFilter;
  #searchText;
  #addModalOpen;
  #exportModal;

  constructor(specRegistry, notify, onInspect) {
    this.#specs = specRegistry;
    this.#notify = notify;
    this.#onInspect = onInspect;
    this.#container = null;
    this.#layerFilter = 'ALL';
    this.#searchText = '';
    this.#addModalOpen = false;
    this.#exportModal = null;
  }

  async mount(container) {
    this.#container = container;
    this.render();
  }

  async refresh() {
    await this.#specs.load();
    this.render();
  }

  render() {
    if (!this.#container) return;
    clear(this.#container);

    const snap = this.#specs.getSnapshot();
    const elements = snap.elements || [];
    const root = el('section', { dataset: { specId: 'surface.map' } }, [
      el('div', { className: 'surface-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('h1', { className: 'surface-title', text: this.#specs.find('surface.map')?.label || 'Layered UI Map' }),
          el('span', { className: 'pill accent', text: `v${snap.version} · ${elements.length} elements` }),
        ]),
        el('div', { className: 'surface-actions', dataset: { specId: 'region.map.toolbar' } }, [
          el('button', {
            type: 'button',
            className: 'primary sm',
            text: '+ Add Element',
            onClick: () => { this.#addModalOpen = true; this.render(); },
          }),
          el('button', {
            type: 'button',
            className: 'sm',
            dataset: { specId: 'ctrl.map.exportMarkdown' },
            text: 'Export Markdown',
            onClick: () => this.#openMarkdownExport(),
          }),
          el('button', {
            type: 'button',
            className: 'sm',
            text: 'Export JSON',
            onClick: () => {
              this.#exportModal = {
                title: 'Layered UI Spec JSON',
                content: JSON.stringify(this.#specs.getSnapshot(), null, 2),
              };
              this.render();
            },
          }),
          el('button', {
            type: 'button',
            className: 'danger sm',
            text: 'Reset Spec',
            onClick: () => this.#safeRun(async () => {
              await this.#specs.reset();
              this.render();
              this.#notify('Spec tree reset to defaults');
            }),
          }),
        ]),
      ]),
    ]);

    const searchInput = el('input', {
      type: 'search',
      value: this.#searchText,
      placeholder: 'Filter elements by id, label, property, or API path...',
      onInput: () => {
        this.#searchText = searchInput.value;
        this.render();
      },
    });
    root.appendChild(el('div', { className: 'search-bar-row' }, [
      searchInput,
      el('div', { className: 'row-meta' }, [
        el('button', {
          type: 'button',
          className: `pill clickable${this.#layerFilter === 'ALL' ? ' accent' : ''}`,
          text: `ALL (${elements.length})`,
          onClick: () => { this.#layerFilter = 'ALL'; this.render(); },
        }),
        ...LAYERS.map((layer) => {
          const count = elements.filter((e) => e.layer === layer.id).length;
          return el('button', {
            type: 'button',
            className: `pill clickable${this.#layerFilter === layer.id ? ' accent' : ''}`,
            text: `${layer.id} (${count})`,
            onClick: () => { this.#layerFilter = layer.id; this.render(); },
          });
        }),
      ]),
    ]));

    const matrix = el('div', { dataset: { specId: 'region.map.matrix' } });
    const needle = this.#searchText.trim().toLowerCase();
    for (const layer of LAYERS) {
      if (this.#layerFilter !== 'ALL' && this.#layerFilter !== layer.id) continue;
      const matched = elements.filter((item) => {
        if (item.layer !== layer.id) return false;
        if (!needle) return true;
        return JSON.stringify(item).toLowerCase().includes(needle);
      });
      if (matched.length === 0 && needle) continue;

      matrix.appendChild(el('div', { className: 'layer-section' }, [
        el('h2', { className: 'result-group-title', text: `${layer.title} (${matched.length})` }),
        el('div', { className: 'layer-grid' }, matched.map((item) => this.#renderElementCard(item))),
      ]));
    }
    root.appendChild(matrix);

    if (this.#addModalOpen) {
      root.appendChild(this.#renderAddElementModal());
    }
    if (this.#exportModal) {
      root.appendChild(this.#renderExportModal(this.#exportModal));
    }
    this.#container.appendChild(root);
  }

  #renderElementCard(item) {
    const props = Object.entries(item.properties || {});
    const behaviors = item.behaviors || [];

    return el('div', { className: 'map-card', dataset: { specId: item.id } }, [
      el('div', { className: 'task-row-main' }, [
        el('span', { className: 'pill purple', text: item.layer }),
        el('strong', { text: item.label }),
        el('span', { className: 'pill', text: item.kind }),
      ]),
      el('div', { className: 'mono muted', text: `${item.id}${item.parentId ? `  ⊂  ${item.parentId}` : '  (root)'}` }),
      item.description && el('div', { className: 'muted', text: item.description }),
      el('div', {}, [
        el('div', { className: 'hub-section-title', text: 'Properties' }),
        props.length === 0
          ? el('span', { className: 'dim', text: 'none' })
          : el('div', { className: 'row-meta' }, props.map(([k, v]) =>
              el('span', { className: 'flow-chip', text: `${k}: ${JSON.stringify(v)}` })
            )),
      ]),
      el('div', {}, [
        el('div', { className: 'hub-section-title', text: 'Behaviors · API Calls & Control Flow' }),
        behaviors.length === 0
          ? el('span', { className: 'dim', text: 'none' })
          : el('div', { className: 'outline-list' }, behaviors.map((b) => el('div', { className: 'trace-item' }, [
              el('div', {}, [
                el('strong', { text: b.trigger || 'trigger' }),
                b.apiCall ? `  ${b.apiCall.method} ${b.apiCall.path}` : '',
              ]),
              (b.controlFlow || []).length > 0 && el('div', { className: 'muted', text: (b.controlFlow || []).join(' → ') }),
            ]))),
      ]),
      el('div', { className: 'surface-actions' }, [
        el('button', {
          type: 'button',
          className: 'sm',
          text: 'Edit in Inspector',
          onClick: () => { if (this.#onInspect) this.#onInspect(item.id); },
        }),
        item.layer !== 'L0' && el('button', {
          type: 'button',
          className: 'danger sm',
          text: 'Remove',
          onClick: () => this.#safeRun(async () => {
            await this.#specs.removeElement(item.id);
            this.render();
            this.#notify(`Removed ${item.id}`);
          }),
        }),
      ]),
    ]);
  }

  #renderAddElementModal() {
    const all = this.#specs.listAll();
    const idInput = el('input', { type: 'text', placeholder: 'e.g. ctrl.today.focusMode' });
    const labelInput = el('input', { type: 'text', placeholder: 'e.g. Focus Mode' });
    const layerSelect = el('select', {}, LAYERS.map((l) => el('option', { value: l.id, text: l.title, selected: l.id === 'L4' })));
    const parentSelect = el('select', {}, all.map((e) => el('option', { value: e.id, text: `${e.layer} · ${e.id} (${e.label})` })));
    const kindInput = el('input', { type: 'text', value: 'control' });
    const descInput = el('input', { type: 'text', placeholder: 'What this element does...' });

    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#addModalOpen = false; this.render(); },
    }, [
      el('form', {
        className: 'modal-card',
        onClick: (ev) => ev.stopPropagation(),
        onSubmit: (ev) => {
          ev.preventDefault();
          if (!idInput.value.trim() || !labelInput.value.trim()) return;
          this.#safeRun(async () => {
            await this.#specs.addElement(parentSelect.value, {
              id: idInput.value.trim(),
              parentId: parentSelect.value,
              layer: layerSelect.value,
              kind: kindInput.value.trim() || 'control',
              label: labelInput.value.trim(),
              description: descInput.value.trim(),
              properties: { visible: true, order: 99 },
              behaviors: [],
            });
            this.#addModalOpen = false;
            this.render();
            this.#notify(`Added element ${idInput.value.trim()}`);
          });
        },
      }, [
        el('h3', { text: 'Add UI Element to 5-Layer Map' }),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Element ID' }), idInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Label' }), labelInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Layer' }), layerSelect]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Parent Element' }), parentSelect]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Kind' }), kindInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Description' }), descInput]),
        el('div', { className: 'surface-actions' }, [
          el('button', { type: 'submit', className: 'primary', text: 'Add Element' }),
          el('button', { type: 'button', className: 'ghost', text: 'Cancel', onClick: () => { this.#addModalOpen = false; this.render(); } }),
        ]),
      ]),
    ]);
  }

  #renderExportModal(modal) {
    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#exportModal = null; this.render(); },
    }, [
      el('div', { className: 'modal-card', onClick: (ev) => ev.stopPropagation() }, [
        el('div', { className: 'surface-header' }, [
          el('h3', { text: modal.title }),
          el('div', { className: 'surface-actions' }, [
            el('button', {
              type: 'button',
              className: 'primary sm',
              text: 'Copy',
              onClick: async () => {
                if (navigator.clipboard) {
                  await navigator.clipboard.writeText(modal.content);
                  this.#notify('Copied to clipboard');
                }
              },
            }),
            el('button', {
              type: 'button',
              className: 'ghost sm',
              text: 'Close',
              onClick: () => { this.#exportModal = null; this.render(); },
            }),
          ]),
        ]),
        el('pre', { className: 'log-pane', text: modal.content }),
      ]),
    ]);
  }

  async #openMarkdownExport() {
    await this.#safeRun(async () => {
      const md = await this.#specs.exportMarkdown();
      this.#exportModal = { title: 'Layered UI Map (Markdown)', content: md };
      this.render();
    });
  }

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'Spec operation failed', 'error');
    }
  }
}

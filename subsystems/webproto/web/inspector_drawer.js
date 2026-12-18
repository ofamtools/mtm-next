import { el, clear } from './dom_helpers.js';

const NEXT_LAYER = { L0: 'L1', L1: 'L2', L2: 'L3', L3: 'L4', L4: 'L4' };

export class InspectorDrawer {
  #specs;
  #flow;
  #notify;
  #container;
  #open;
  #selectedId;
  #hoveredEl;
  #addingChild;
  #boundMouseOver;
  #boundMouseOut;
  #boundClick;

  constructor(specRegistry, controlFlow, notify) {
    this.#specs = specRegistry;
    this.#flow = controlFlow;
    this.#notify = notify;
    this.#container = null;
    this.#open = false;
    this.#selectedId = 'surface.today';
    this.#hoveredEl = null;
    this.#addingChild = false;
    this.#boundMouseOver = (ev) => this.#onPointerOver(ev);
    this.#boundMouseOut = (ev) => this.#onPointerOut(ev);
    this.#boundClick = (ev) => this.#onInspectClick(ev);
  }

  mount(container) {
    this.#container = container;
    this.#flow.subscribe(() => {
      if (this.#open) this.#renderTraceOnly();
    });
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
    this.#addingChild = false;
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

    const spec = this.#specs.find(this.#selectedId) || this.#specs.find('shell.workspace');
    const panel = el('aside', { className: 'inspector-dock', dataset: { specId: 'surface.inspector' } }, [
      el('div', { className: 'surface-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('strong', { text: 'Spec Inspector' }),
          el('span', { className: 'pill purple', text: 'Click any UI element' }),
        ]),
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Close',
          onClick: () => this.setOpen(false),
        }),
      ]),
    ]);

    if (spec) {
      panel.appendChild(this.#renderBreadcrumb(spec));
      panel.appendChild(this.#renderElementForm(spec));
      if (this.#addingChild) {
        panel.appendChild(this.#renderAddChildForm(spec));
      }
    } else {
      panel.appendChild(el('div', { className: 'panel muted', text: 'Select any element to inspect its specification.' }));
    }

    panel.appendChild(this.#renderTracePanel());
    this.#container.appendChild(panel);
    this.#highlightSelected();
  }

  #renderBreadcrumb(spec) {
    const chain = this.#specs.ancestorsOf(spec.id);
    const items = [];
    chain.forEach((node, idx) => {
      if (idx > 0) items.push(el('span', { className: 'dim', text: '›' }));
      items.push(el('button', {
        type: 'button',
        className: `pill clickable${node.id === spec.id ? ' accent' : ''}`,
        text: `${node.layer} ${node.label}`,
        onClick: () => this.select(node.id),
      }));
    });
    return el('div', { className: 'breadcrumb' }, items);
  }

  #renderElementForm(spec) {
    const labelInput = el('input', { type: 'text', value: spec.label || '' });
    const descInput = el('input', { type: 'text', value: spec.description || '' });

    const propRows = Object.entries(spec.properties || {}).map(([k, v]) => ({
      key: k,
      raw: JSON.stringify(v),
    }));
    const propsContainer = el('div', { className: 'outline-list' });

    const renderPropRows = () => {
      clear(propsContainer);
      propRows.forEach((row, idx) => {
        const kInput = el('input', {
          type: 'text',
          value: row.key,
          placeholder: 'property key',
          onInput: () => { row.key = kInput.value; },
        });
        const vInput = el('input', {
          type: 'text',
          value: row.raw,
          placeholder: 'JSON value (e.g. true, 0, "dark")',
          onInput: () => { row.raw = vInput.value; },
        });
        propsContainer.appendChild(el('div', { className: 'row-meta' }, [
          kInput,
          vInput,
          el('button', {
            type: 'button',
            className: 'ghost sm',
            text: '×',
            onClick: () => {
              propRows.splice(idx, 1);
              renderPropRows();
            },
          }),
        ]));
      });
    };
    renderPropRows();

    const behaviorsDraft = structuredClone(spec.behaviors || []);
    const behaviorsContainer = el('div', { className: 'outline-list' });

    const renderBehaviorRows = () => {
      clear(behaviorsContainer);
      behaviorsDraft.forEach((beh, idx) => {
        const trigInput = el('input', {
          type: 'text',
          value: beh.trigger || '',
          placeholder: 'trigger (click, submit...)',
          onInput: () => { beh.trigger = trigInput.value; },
        });
        const methodSelect = el('select', {
          onChange: () => {
            if (!beh.apiCall) beh.apiCall = { method: 'GET', path: '' };
            beh.apiCall.method = methodSelect.value;
          },
        }, ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map((m) =>
          el('option', { value: m, text: m, selected: (beh.apiCall?.method || 'GET') === m })
        ));
        const pathInput = el('input', {
          type: 'text',
          value: beh.apiCall?.path || '',
          placeholder: '/prototype/api/...',
          onInput: () => {
            if (pathInput.value.trim()) {
              if (!beh.apiCall) beh.apiCall = { method: methodSelect.value, path: '' };
              beh.apiCall.path = pathInput.value.trim();
            } else {
              beh.apiCall = null;
            }
          },
        });
        const payloadInput = el('input', {
          type: 'text',
          value: beh.apiCall?.payloadTemplate ? JSON.stringify(beh.apiCall.payloadTemplate) : '',
          placeholder: '{"key":"{{value}}"}',
          onInput: () => {
            if (!beh.apiCall) beh.apiCall = { method: methodSelect.value, path: pathInput.value.trim() };
            if (!payloadInput.value.trim()) {
              beh.apiCall.payloadTemplate = {};
              return;
            }
            try {
              beh.apiCall.payloadTemplate = JSON.parse(payloadInput.value);
            } catch {
              // keep previous valid template until valid JSON is entered
            }
          },
        });
        const flowArea = el('textarea', {
          rows: 3,
          placeholder: 'One control-flow step per line...',
          onInput: () => {
            beh.controlFlow = flowArea.value.split('\n').map((s) => s.trim()).filter(Boolean);
          },
        }, (beh.controlFlow || []).join('\n'));

        behaviorsContainer.appendChild(el('div', { className: 'panel' }, [
          el('div', { className: 'task-row-main' }, [
            el('strong', { text: `Behavior #${idx + 1}` }),
            el('button', {
              type: 'button',
              className: 'ghost sm',
              text: 'Remove',
              onClick: () => {
                behaviorsDraft.splice(idx, 1);
                renderBehaviorRows();
              },
            }),
          ]),
          el('div', { className: 'field-stack' }, [el('label', { text: 'Trigger' }), trigInput]),
          el('div', { className: 'row-meta' }, [methodSelect, pathInput]),
          el('div', { className: 'field-stack' }, [el('label', { text: 'Payload Template (JSON)' }), payloadInput]),
          el('div', { className: 'field-stack' }, [el('label', { text: 'Control Flow Steps' }), flowArea]),
        ]));
      });
    };
    renderBehaviorRows();

    return el('form', {
      className: 'panel',
      dataset: { specId: 'region.inspector.editor' },
      onSubmit: (ev) => {
        ev.preventDefault();
        const nextProps = {};
        for (const row of propRows) {
          const key = row.key.trim();
          if (!key) continue;
          try {
            nextProps[key] = JSON.parse(row.raw);
          } catch {
            nextProps[key] = row.raw;
          }
        }
        this.#safeRun(async () => {
          await this.#specs.updateElement(spec.id, {
            label: labelInput.value.trim() || spec.label,
            description: descInput.value.trim(),
            properties: nextProps,
            behaviors: behaviorsDraft,
          });
          this.#notify(`Saved spec for ${spec.id}`);
        });
      },
    }, [
      el('div', { className: 'mono muted', text: `${spec.layer} · ${spec.id} (${spec.kind})` }),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Label' }), labelInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Description' }), descInput]),

      el('div', { className: 'surface-header' }, [
        el('div', { className: 'hub-section-title', text: 'Properties' }),
        el('button', {
          type: 'button',
          className: 'sm',
          text: '+ Add property',
          onClick: () => {
            propRows.push({ key: '', raw: 'true' });
            renderPropRows();
          },
        }),
      ]),
      propsContainer,

      el('div', { className: 'surface-header' }, [
        el('div', { className: 'hub-section-title', text: 'Behaviors (API Calls & Control Flow)' }),
        el('button', {
          type: 'button',
          className: 'sm',
          text: '+ Add behavior',
          onClick: () => {
            behaviorsDraft.push({
              id: `${spec.id}.b${behaviorsDraft.length + 1}`,
              trigger: 'click',
              apiCall: { method: 'GET', path: '/prototype/api/today' },
              controlFlow: ['callApi("GET", "/prototype/api/today")'],
            });
            renderBehaviorRows();
          },
        }),
      ]),
      behaviorsContainer,

      el('div', { className: 'surface-actions', style: 'margin-top: 10px;' }, [
        el('button', { type: 'submit', className: 'primary sm', dataset: { specId: 'ctrl.inspector.saveSpec' }, text: 'Save Spec' }),
        el('button', {
          type: 'button',
          className: 'sm',
          text: '+ Add Child Element',
          onClick: () => {
            this.#addingChild = !this.#addingChild;
            this.render();
          },
        }),
        spec.layer !== 'L0' && el('button', {
          type: 'button',
          className: 'danger sm',
          text: 'Remove Element',
          onClick: () => this.#safeRun(async () => {
            const parent = spec.parentId || 'shell.workspace';
            await this.#specs.removeElement(spec.id);
            this.#selectedId = parent;
            this.render();
            this.#notify(`Removed ${spec.id}`);
          }),
        }),
      ]),
    ]);
  }

  #renderAddChildForm(parentSpec) {
    const suggestedLayer = NEXT_LAYER[parentSpec.layer] || 'L4';
    const idInput = el('input', { type: 'text', placeholder: `e.g. custom.${parentSpec.id.split('.').pop()}.btn` });
    const labelInput = el('input', { type: 'text', placeholder: 'Button or component label' });
    const kindInput = el('input', { type: 'text', value: suggestedLayer === 'L4' ? 'control' : 'component' });
    const pathInput = el('input', { type: 'text', placeholder: 'Optional API path (e.g. /prototype/api/today)' });

    return el('form', {
      className: 'panel',
      onSubmit: (ev) => {
        ev.preventDefault();
        if (!idInput.value.trim() || !labelInput.value.trim()) return;
        const behaviors = pathInput.value.trim()
          ? [{
              id: `${idInput.value.trim()}.click`,
              trigger: 'click',
              apiCall: { method: 'GET', path: pathInput.value.trim() },
              controlFlow: [`callApi("GET", "${pathInput.value.trim()}")`, 'showToast("Custom control ran")'],
            }]
          : [];
        this.#safeRun(async () => {
          await this.#specs.addElement(parentSpec.id, {
            id: idInput.value.trim(),
            parentId: parentSpec.id,
            layer: suggestedLayer,
            kind: kindInput.value.trim() || 'control',
            label: labelInput.value.trim(),
            properties: { visible: true, order: 99 },
            behaviors,
          });
          this.#addingChild = false;
          this.#selectedId = idInput.value.trim();
          this.render();
          this.#notify(`Added child ${idInput.value.trim()}`);
        });
      },
    }, [
      el('strong', { text: `Add ${suggestedLayer} Child under ${parentSpec.id}` }),
      el('div', { className: 'field-stack' }, [el('label', { text: 'ID' }), idInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Label' }), labelInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Kind' }), kindInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'API Path (optional)' }), pathInput]),
      el('div', { className: 'surface-actions' }, [
        el('button', { type: 'submit', className: 'primary sm', text: 'Create Child' }),
        el('button', { type: 'button', className: 'ghost sm', text: 'Cancel', onClick: () => { this.#addingChild = false; this.render(); } }),
      ]),
    ]);
  }

  #renderTracePanel() {
    const entries = this.#flow.getTrace();
    const list = el('div', { className: 'trace-list', dataset: { role: 'trace-list' } });
    this.#populateTraceList(list, entries);

    return el('div', { className: 'panel', dataset: { specId: 'region.inspector.trace' } }, [
      el('div', { className: 'surface-header' }, [
        el('strong', { text: `Live Control Flow Trace (${entries.length})` }),
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Clear',
          onClick: () => this.#flow.clearTrace(),
        }),
      ]),
      list,
    ]);
  }

  #renderTraceOnly() {
    if (!this.#container) return;
    const list = this.#container.querySelector('[data-role="trace-list"]');
    if (!list) return;
    clear(list);
    this.#populateTraceList(list, this.#flow.getTrace());
  }

  #populateTraceList(list, entries) {
    if (entries.length === 0) {
      list.appendChild(el('div', { className: 'muted', text: 'Interact with the prototype to watch live API calls and control-flow steps.' }));
      return;
    }
    for (const entry of entries) {
      if (entry.kind === 'api') {
        const tone = entry.status >= 400 ? 'red' : 'green';
        list.appendChild(el('div', { className: 'trace-item' }, [
          el('span', { className: `pill ${tone}`, text: `${entry.method} ${entry.status}` }),
          ` ${entry.path} (${entry.durationMs}ms)`,
        ]));
      } else {
        list.appendChild(el('div', { className: 'trace-item' }, [
          el('span', { className: 'pill purple', text: 'FLOW' }),
          ` ${entry.step}`,
          entry.elementId ? ` · ${entry.elementId}` : '',
        ]));
      }
    }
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

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'Inspector error', 'error');
    }
  }
}

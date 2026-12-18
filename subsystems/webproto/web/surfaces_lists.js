import { el, clear } from './dom_helpers.js';

export class ListsSurface {
  #api;
  #specs;
  #flow;
  #notify;
  #onNavigate;
  #container;
  #hub;
  #selectedId;
  #detail;
  #viewMode;
  #createModalOpen;

  constructor(apiClient, specRegistry, controlFlow, notify, onNavigate) {
    this.#api = apiClient;
    this.#specs = specRegistry;
    this.#flow = controlFlow;
    this.#notify = notify;
    this.#onNavigate = onNavigate;
    this.#container = null;
    this.#hub = null;
    this.#selectedId = null;
    this.#detail = null;
    this.#viewMode = 'list';
    this.#createModalOpen = false;
  }

  async mount(container) {
    this.#container = container;
    this.#viewMode = this.#specs.property('surface.lists', 'defaultView', 'list') || 'list';
    await this.refresh();
  }

  async refresh() {
    this.#flow.recordStep('refreshSurface("lists")', { elementId: 'surface.lists' });
    this.#hub = await this.#api.getLists();
    const allIds = [
      ...(this.#hub.checklists || []).map((c) => c.id),
      ...(this.#hub.smartLists || []).map((s) => s.id),
    ];
    if (!this.#selectedId || !allIds.includes(this.#selectedId)) {
      this.#selectedId = allIds[0] || null;
    }
    if (this.#selectedId) {
      this.#detail = await this.#api.getList(this.#selectedId);
    } else {
      this.#detail = null;
    }
    this.render();
  }

  async selectList(id) {
    this.#selectedId = id;
    this.#detail = await this.#api.getList(id);
    this.render();
  }

  render() {
    if (!this.#container) return;
    clear(this.#container);

    const root = el('section', { dataset: { specId: 'surface.lists' } }, [
      el('div', { className: 'surface-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('h1', { className: 'surface-title', text: this.#specs.find('surface.lists')?.label || 'Lists' }),
          el('span', { className: 'pill', text: `${(this.#hub?.checklists || []).length} checklists · ${(this.#hub?.smartLists || []).length} smart lists` }),
        ]),
        el('div', { className: 'surface-actions' }, [
          el('button', {
            type: 'button',
            className: 'primary',
            dataset: { specId: 'ctrl.lists.create' },
            text: '+ New Checklist / Smart List',
            onClick: () => { this.#createModalOpen = true; this.render(); },
          }),
        ]),
      ]),
    ]);

    const layout = el('div', { className: 'lists-layout' }, [
      this.#renderHubSidebar(),
      this.#renderDetailPane(),
    ]);
    root.appendChild(layout);

    if (this.#createModalOpen) {
      root.appendChild(this.#renderCreateModal());
    }
    this.#container.appendChild(root);
  }

  #renderHubSidebar() {
    const sidebar = el('aside', { className: 'panel', dataset: { specId: 'region.lists.hub' } });

    if (this.#hub?.today) {
      sidebar.appendChild(el('div', { className: 'hub-section-title', text: 'Pinned' }));
      sidebar.appendChild(el('div', {
        className: 'hub-item',
        onClick: () => { if (this.#onNavigate) this.#onNavigate('surface.today'); },
      }, [
        el('div', { className: 'task-row-main' }, [
          el('strong', { text: this.#hub.today.title || 'Today' }),
          el('span', { className: 'pill accent', text: 'Pinned' }),
        ]),
        el('div', { className: 'row-meta' }, [
          el('span', { className: 'pill amber', text: `${this.#hub.today.stateCounts?.open ?? 0} open` }),
          el('span', { className: 'pill green', text: `${this.#hub.today.stateCounts?.done ?? 0} done` }),
        ]),
      ]));
    }

    sidebar.appendChild(el('div', { className: 'hub-section-title', text: 'Agent & Custom Checklists' }));
    const checklists = this.#hub?.checklists || [];
    if (checklists.length === 0) {
      sidebar.appendChild(el('div', { className: 'muted', text: 'No checklists yet.' }));
    }
    for (const item of checklists) {
      const pills = (item.states || []).map((st) =>
        el('span', { className: 'pill', text: `${st}: ${item.stateCounts?.[st] ?? 0}` })
      );
      sidebar.appendChild(el('div', {
        className: `hub-item${this.#selectedId === item.id ? ' active' : ''}`,
        onClick: () => this.#safeRun(() => this.selectList(item.id)),
      }, [
        el('div', { className: 'task-row-main' }, [
          el('strong', { text: item.title }),
          el('span', { className: 'pill', text: String(item.totalCount ?? 0) }),
        ]),
        el('div', { className: 'row-meta' }, pills),
      ]));
    }

    sidebar.appendChild(el('div', { className: 'hub-section-title', text: 'Saved Smart Lists' }));
    const smarts = this.#hub?.smartLists || [];
    if (smarts.length === 0) {
      sidebar.appendChild(el('div', { className: 'muted', text: 'Save a query from Search to pin a Smart List.' }));
    }
    for (const s of smarts) {
      sidebar.appendChild(el('div', {
        className: `hub-item${this.#selectedId === s.id ? ' active' : ''}`,
        onClick: () => this.#safeRun(() => this.selectList(s.id)),
      }, [
        el('div', { className: 'task-row-main' }, [
          el('strong', { text: s.title }),
          el('span', { className: 'pill purple', text: 'Smart' }),
        ]),
        s.queryText && el('div', { className: 'mono muted', text: `q: "${s.queryText}"` }),
      ]));
    }
    return sidebar;
  }

  #renderDetailPane() {
    const detail = this.#detail;
    const pane = el('div', { className: 'panel', dataset: { specId: 'region.lists.detail' } });
    if (!detail) {
      pane.appendChild(el('div', { className: 'muted', text: 'Select a checklist or smart list to inspect its items.' }));
      return pane;
    }

    const header = el('div', { className: 'surface-header' }, [
      el('div', { className: 'surface-title-group' }, [
        el('h2', { className: 'surface-title', text: detail.title }),
        el('span', { className: `pill ${detail.kind === 'smart' ? 'purple' : 'cyan'}`, text: detail.kind }),
      ]),
      detail.kind !== 'smart' && el('div', { className: 'surface-actions' }, [
        ['list', 'grouped', 'kanban'].map((mode) => el('button', {
          type: 'button',
          className: `sm${this.#viewMode === mode ? ' primary' : ''}`,
          text: mode[0].toUpperCase() + mode.slice(1),
          onClick: () => { this.#viewMode = mode; this.render(); },
        })),
      ].flat()),
    ]);
    pane.appendChild(header);

    if (detail.description) {
      pane.appendChild(el('p', { className: 'muted', text: detail.description }));
    }

    if (detail.kind === 'smart') {
      const filters = Object.entries(detail.filters || {}).map(([k, v]) =>
        el('span', { className: 'pill accent', text: `${k}=${v}` })
      );
      pane.appendChild(el('div', { className: 'state-bar' }, [
        el('span', { className: 'mono', text: `Query: "${detail.queryText || '*'}"` }),
        ...filters,
        el('button', {
          type: 'button',
          className: 'sm',
          text: 'Open in Search',
          onClick: () => { if (this.#onNavigate) this.#onNavigate('surface.search', { q: detail.queryText, ...(detail.filters || {}) }); },
        }),
      ]));
    } else {
      pane.appendChild(this.#renderStateManager(detail));
      pane.appendChild(this.#renderQuickAddItem(detail));
    }

    const activeItems = (detail.items || []).filter((i) => !i.archived);
    if (this.#viewMode === 'kanban' && detail.kind !== 'smart') {
      pane.appendChild(this.#renderKanban(detail, activeItems));
    } else if (this.#viewMode === 'grouped' && detail.kind !== 'smart') {
      pane.appendChild(this.#renderGrouped(detail, activeItems));
    } else {
      pane.appendChild(this.#renderFlatList(detail, activeItems));
    }

    return pane;
  }

  #renderStateManager(detail) {
    const states = detail.states || [];
    const newStateInput = el('input', { type: 'text', placeholder: 'Add custom state...' });
    return el('div', { className: 'state-bar', dataset: { specId: 'comp.lists.stateBar' } }, [
      ...states.map((st, idx) => el('span', { className: 'pill' }, [
        el('span', { text: `${st} (${detail.stateCounts?.[st] ?? 0})` }),
        idx > 0 && el('button', {
          type: 'button',
          className: 'ghost sm',
          text: '←',
          title: 'Move left',
          onClick: () => this.#reorderState(detail, idx, idx - 1),
        }),
        idx < states.length - 1 && el('button', {
          type: 'button',
          className: 'ghost sm',
          text: '→',
          title: 'Move right',
          onClick: () => this.#reorderState(detail, idx, idx + 1),
        }),
      ])),
      el('form', {
        className: 'row-meta',
        onSubmit: (ev) => {
          ev.preventDefault();
          const name = newStateInput.value.trim();
          if (!name || states.includes(name)) return;
          this.#safeRun(async () => {
            await this.#api.updateListStates(detail.id, { states: [...states, name] });
            await this.refresh();
            this.#notify(`Added state "${name}"`);
          });
        },
      }, [
        newStateInput,
        el('button', { type: 'submit', className: 'sm', text: '+ Add State' }),
      ]),
    ]);
  }

  #renderQuickAddItem(detail) {
    const input = el('input', { type: 'text', placeholder: 'Add checklist item...' });
    const statusSelect = el('select', {}, (detail.states || ['open']).map((st) =>
      el('option', { value: st, text: st })
    ));
    return el('form', {
      className: 'quick-add-bar',
      onSubmit: (ev) => {
        ev.preventDefault();
        this.#safeRun(async () => {
          await this.#api.addListItem(detail.id, { title: input.value, itemStatus: statusSelect.value });
          input.value = '';
          await this.refresh();
        });
      },
    }, [
      input,
      statusSelect,
      el('button', { type: 'submit', className: 'primary sm', text: '+ Add item' }),
      el('button', {
        type: 'button',
        className: 'sm',
        text: '+ Blank spacer',
        onClick: () => this.#safeRun(async () => {
          await this.#api.addListItem(detail.id, { title: '', itemStatus: (detail.states || ['open'])[0] });
          await this.refresh();
        }),
      }),
    ]);
  }

  #renderFlatList(detail, items) {
    const list = el('div', { className: 'outline-list' });
    if (items.length === 0) {
      list.appendChild(el('div', { className: 'muted', text: 'No items in this list yet.' }));
      return list;
    }
    for (const item of items) {
      list.appendChild(this.#renderItemRow(detail, item));
    }
    return list;
  }

  #renderGrouped(detail, items) {
    const wrap = el('div');
    for (const st of (detail.states || [])) {
      const groupItems = items.filter((i) => !i.isBlank && i.itemStatus === st);
      wrap.appendChild(el('div', { className: 'result-group' }, [
        el('h4', { className: 'result-group-title', text: `${st} (${groupItems.length})` }),
        el('div', { className: 'outline-list' }, groupItems.map((i) => this.#renderItemRow(detail, i))),
      ]));
    }
    return wrap;
  }

  #renderKanban(detail, items) {
    return el('div', { className: 'kanban-grid' }, (detail.states || []).map((st) => {
      const colItems = items.filter((i) => !i.isBlank && i.itemStatus === st);
      return el('div', { className: 'kanban-col' }, [
        el('div', { className: 'kanban-col-head' }, [
          el('span', { text: st }),
          el('span', { className: 'pill', text: String(colItems.length) }),
        ]),
        ...colItems.map((i) => this.#renderItemRow(detail, i)),
      ]);
    }));
  }

  #renderItemRow(detail, item) {
    if (item.isBlank || item.title === '') {
      const blankInput = el('input', {
        type: 'text',
        value: '',
        placeholder: 'Blank spacer — click to type (Esc keeps spacer)',
        onKeydown: (ev) => {
          if (ev.key === 'Escape') {
            ev.preventDefault();
            blankInput.value = '';
            blankInput.blur();
          } else if (ev.key === 'Enter' && blankInput.value.trim()) {
            this.#safeRun(async () => {
              await this.#api.updateListItem(detail.id, item.id, { title: blankInput.value.trim() });
              await this.refresh();
            });
          }
        },
      });
      return el('div', { className: 'blank-spacer', dataset: { specId: 'comp.lists.itemRow' } }, [
        el('span', { className: 'dim mono', text: '·' }),
        blankInput,
        el('div', { className: 'row-actions' }, [
          el('button', {
            type: 'button',
            className: 'ghost sm',
            text: 'Archive',
            onClick: () => this.#safeRun(async () => {
              await this.#api.updateListItem(detail.id, item.id, { archive: true });
              await this.refresh();
            }),
          }),
        ]),
      ]);
    }

    const states = detail.states && detail.states.length > 0 ? detail.states : [item.itemStatus || 'open'];
    const select = el('select', {
      onChange: () => this.#safeRun(async () => {
        await this.#api.updateListItem(detail.id, item.id, { itemStatus: select.value });
        await this.refresh();
      }),
    }, states.map((st) => el('option', { value: st, text: st, selected: st === item.itemStatus })));

    return el('div', { className: 'step-row', dataset: { specId: 'comp.lists.itemRow', itemId: item.id } }, [
      detail.kind !== 'smart'
        ? select
        : el('span', { className: 'pill', text: item.itemStatus || 'open' }),
      el('span', { className: 'inline-title', text: item.title }),
      item.assignee && el('span', { className: 'pill cyan', text: `@${item.assignee}` }),
      detail.kind !== 'smart' && el('div', { className: 'row-actions' }, [
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Archive',
          onClick: () => this.#safeRun(async () => {
            await this.#api.updateListItem(detail.id, item.id, { archive: true });
            await this.refresh();
          }),
        }),
      ]),
    ]);
  }

  #renderCreateModal() {
    const kindSelect = el('select', {}, [
      el('option', { value: 'checklist', text: 'Arbitrary-State Checklist' }),
      el('option', { value: 'smart', text: 'Saved Smart List' }),
    ]);
    const titleInput = el('input', { type: 'text', placeholder: 'List title...' });
    const statesInput = el('input', {
      type: 'text',
      value: (this.#specs.property('surface.lists', 'defaultStates', ['not_started', 'started', 'completed', 'blocked']) || []).join(', '),
      placeholder: 'Comma-separated states (e.g. not_started, started, completed, blocked)',
    });
    const queryInput = el('input', { type: 'text', placeholder: 'Smart list query text (optional)' });

    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#createModalOpen = false; this.render(); },
    }, [
      el('form', {
        className: 'modal-card',
        onClick: (ev) => ev.stopPropagation(),
        onSubmit: (ev) => {
          ev.preventDefault();
          if (!titleInput.value.trim()) return;
          const kind = kindSelect.value;
          const payload = kind === 'smart'
            ? { kind: 'smart', title: titleInput.value.trim(), queryText: queryInput.value.trim() }
            : {
                kind: 'checklist',
                title: titleInput.value.trim(),
                states: statesInput.value.split(',').map((s) => s.trim()).filter(Boolean),
              };
          this.#safeRun(async () => {
            const created = await this.#api.createList(payload);
            this.#createModalOpen = false;
            this.#selectedId = created.id;
            await this.refresh();
            this.#notify(`Created ${kind} "${created.title}"`);
          });
        },
      }, [
        el('h3', { text: 'New Checklist or Smart List' }),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Kind' }), kindSelect]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Title' }), titleInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Custom States (checklist)' }), statesInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Query Text (smart list)' }), queryInput]),
        el('div', { className: 'surface-actions' }, [
          el('button', { type: 'submit', className: 'primary', text: 'Create' }),
          el('button', { type: 'button', className: 'ghost', text: 'Cancel', onClick: () => { this.#createModalOpen = false; this.render(); } }),
        ]),
      ]),
    ]);
  }

  #reorderState(detail, fromIdx, toIdx) {
    const next = [...(detail.states || [])];
    const [moved] = next.splice(fromIdx, 1);
    next.splice(toIdx, 0, moved);
    this.#safeRun(async () => {
      await this.#api.updateListStates(detail.id, { states: next });
      await this.refresh();
    });
  }

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'List operation failed', 'error');
    }
  }
}

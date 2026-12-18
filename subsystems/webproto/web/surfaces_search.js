import { el, clear } from './dom_helpers.js';

export class SearchSurface {
  #api;
  #specs;
  #flow;
  #notify;
  #container;
  #query;
  #result;
  #saveModalOpen;

  constructor(apiClient, specRegistry, controlFlow, notify) {
    this.#api = apiClient;
    this.#specs = specRegistry;
    this.#flow = controlFlow;
    this.#notify = notify;
    this.#container = null;
    this.#query = {
      q: '',
      status: '',
      tag: '',
      assignee: '',
      aiCapable: '',
      kind: '',
      groupBy: 'status',
    };
    this.#result = null;
    this.#saveModalOpen = false;
  }

  async mount(container, initialQuery = null) {
    this.#container = container;
    if (initialQuery && typeof initialQuery === 'object') {
      this.#query = {
        ...this.#query,
        ...initialQuery,
      };
    } else {
      const defaultGroup = this.#specs.property('surface.search', 'groupBy', 'status');
      this.#query.groupBy = defaultGroup || 'status';
    }
    await this.refresh();
  }

  async refresh() {
    this.#flow.recordStep('callApi("GET", "/prototype/api/search")', { elementId: 'surface.search' });
    this.#result = await this.#api.search(this.#query);
    this.render();
  }

  render() {
    if (!this.#container) return;
    clear(this.#container);

    const root = el('section', { dataset: { specId: 'surface.search' } }, [
      el('div', { className: 'surface-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('h1', { className: 'surface-title', text: this.#specs.find('surface.search')?.label || 'Search & Facets' }),
          el('span', { className: 'pill accent', text: `${this.#result?.totalCount ?? 0} matches` }),
        ]),
        el('div', { className: 'surface-actions' }, [
          el('button', {
            type: 'button',
            className: 'primary',
            dataset: { specId: 'ctrl.search.saveSmartList' },
            text: 'Save as Smart List',
            onClick: () => { this.#saveModalOpen = true; this.render(); },
          }),
        ]),
      ]),
    ]);

    root.appendChild(this.#renderQueryBar());
    root.appendChild(this.#renderActiveChips());
    root.appendChild(this.#renderFacets());
    root.appendChild(this.#renderResults());

    if (this.#saveModalOpen) {
      root.appendChild(this.#renderSaveModal());
    }
    this.#container.appendChild(root);
  }

  #renderQueryBar() {
    const searchInput = el('input', {
      type: 'search',
      value: this.#query.q,
      placeholder: 'Search tasks, steps, checklists, pipelines...',
      onKeydown: (ev) => {
        if (ev.key === 'Enter') {
          this.#query.q = searchInput.value.trim();
          this.#safeRun(() => this.refresh());
        }
      },
    });
    const groupSelect = el('select', {
      onChange: () => {
        this.#query.groupBy = groupSelect.value;
        this.#safeRun(() => this.refresh());
      },
    }, ['none', 'status', 'kind', 'assignee', 'queueName'].map((g) =>
      el('option', { value: g, text: `Group by: ${g}`, selected: this.#query.groupBy === g })
    ));

    return el('div', { className: 'search-bar-row', dataset: { specId: 'region.search.queryBar' } }, [
      searchInput,
      groupSelect,
      el('button', {
        type: 'button',
        className: 'primary',
        text: 'Search',
        onClick: () => {
          this.#query.q = searchInput.value.trim();
          this.#safeRun(() => this.refresh());
        },
      }),
    ]);
  }

  #renderActiveChips() {
    const activeEntries = Object.entries(this.#query).filter(
      ([k, v]) => k !== 'groupBy' && String(v || '').trim() !== ''
    );
    if (activeEntries.length === 0) return null;

    return el('div', { className: 'active-chips' }, [
      ...activeEntries.map(([field, val]) => el('button', {
        type: 'button',
        className: 'pill accent clickable',
        text: `${field}: ${val} ×`,
        onClick: () => {
          this.#query[field] = '';
          this.#safeRun(() => this.refresh());
        },
      })),
      el('button', {
        type: 'button',
        className: 'ghost sm',
        text: 'Clear all',
        onClick: () => {
          this.#query = { q: '', status: '', tag: '', assignee: '', aiCapable: '', kind: '', groupBy: this.#query.groupBy };
          this.#safeRun(() => this.refresh());
        },
      }),
    ]);
  }

  #renderFacets() {
    const facets = this.#result?.facets || [];
    const wrap = el('div', { className: 'facet-groups', dataset: { specId: 'region.search.facets' } });
    if (facets.length === 0) {
      wrap.appendChild(el('div', { className: 'muted', text: 'No facets available.' }));
      return wrap;
    }
    for (const group of facets) {
      wrap.appendChild(el('div', { className: 'facet-row' }, [
        el('span', { className: 'facet-label', text: group.label || group.field }),
        ...(group.values || []).map((val) => {
          const isActive = String(this.#query[group.field] || '') === String(val.value);
          return el('button', {
            type: 'button',
            className: `pill clickable${isActive ? ' accent' : ''}`,
            text: `${val.label || val.value} (${val.count})`,
            onClick: () => {
              this.#query[group.field] = isActive ? '' : String(val.value);
              this.#safeRun(() => this.refresh());
            },
          });
        }),
      ]));
    }
    return wrap;
  }

  #renderResults() {
    const items = this.#result?.items || [];
    const container = el('div', { dataset: { specId: 'region.search.results' } });
    if (items.length === 0) {
      container.appendChild(el('div', { className: 'panel muted', text: 'No matching records for the active query and facets.' }));
      return container;
    }

    const groupBy = this.#query.groupBy;
    if (!groupBy || groupBy === 'none') {
      container.appendChild(el('div', { className: 'outline-list' }, items.map((item) => this.#renderRecordRow(item))));
      return container;
    }

    const grouped = new Map();
    for (const item of items) {
      const key = String(item[groupBy] || 'unassigned');
      if (!grouped.has(key)) grouped.set(key, []);
      grouped.get(key).push(item);
    }

    for (const [groupName, groupItems] of grouped.entries()) {
      container.appendChild(el('div', { className: 'result-group' }, [
        el('h3', { className: 'result-group-title', text: `${groupName} (${groupItems.length})` }),
        el('div', { className: 'outline-list' }, groupItems.map((item) => this.#renderRecordRow(item))),
      ]));
    }
    return container;
  }

  #renderRecordRow(item) {
    return el('div', { className: 'task-card' }, [
      el('div', { className: 'task-row-main' }, [
        el('span', { className: 'pill cyan', text: item.kind }),
        el('span', { className: 'inline-title', text: item.title || '(blank spacer)' }),
        el('div', { className: 'row-meta' }, [
          item.status && el('span', { className: `pill ${item.status === 'done' ? 'green' : 'amber'}`, text: item.status }),
          item.assignee && el('span', { className: 'pill', text: `@${item.assignee}` }),
          item.aiCapable && el('span', { className: 'pill purple', text: 'AI ✓' }),
          item.queueName && el('span', { className: 'pill', text: `#${item.queueName}` }),
          ...(item.tags || []).map((t) => el('span', { className: 'pill', text: t })),
        ]),
      ]),
    ]);
  }

  #renderSaveModal() {
    const titleInput = el('input', {
      type: 'text',
      placeholder: 'Smart list title (e.g. AI-Ready Open Steps)...',
      value: this.#query.q ? `Search: ${this.#query.q}` : 'Filtered View',
    });
    const filters = {};
    for (const key of ['status', 'tag', 'assignee', 'aiCapable', 'kind', 'groupBy']) {
      if (this.#query[key]) filters[key] = String(this.#query[key]);
    }

    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#saveModalOpen = false; this.render(); },
    }, [
      el('form', {
        className: 'modal-card',
        onClick: (ev) => ev.stopPropagation(),
        onSubmit: (ev) => {
          ev.preventDefault();
          if (!titleInput.value.trim()) return;
          this.#safeRun(async () => {
            await this.#api.createList({
              kind: 'smart',
              title: titleInput.value.trim(),
              queryText: this.#query.q,
              filters,
            });
            this.#saveModalOpen = false;
            this.render();
            this.#notify(`Saved Smart List "${titleInput.value.trim()}"`);
          });
        },
      }, [
        el('h3', { text: 'Save Search as Smart List' }),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Title' }), titleInput]),
        el('div', { className: 'mono muted', text: `Filters: ${JSON.stringify({ q: this.#query.q, ...filters })}` }),
        el('div', { className: 'surface-actions' }, [
          el('button', { type: 'submit', className: 'primary', text: 'Save Smart List' }),
          el('button', { type: 'button', className: 'ghost', text: 'Cancel', onClick: () => { this.#saveModalOpen = false; this.render(); } }),
        ]),
      ]),
    ]);
  }

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'Search failed', 'error');
    }
  }
}

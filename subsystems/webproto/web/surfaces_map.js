import { el, clear } from './dom_helpers.js';
import {
  SpecInspectorPanel,
  COMPONENT_KINDS,
  layerToneClass,
  makeUniqueElementId,
} from './spec_inspector_panel.js';

const BUILTIN_SCREENS = [
  { id: 'surface.today', fallbackLabel: 'Today' },
  { id: 'surface.lists', fallbackLabel: 'Lists' },
  { id: 'surface.search', fallbackLabel: 'Search' },
  { id: 'surface.pipelines', fallbackLabel: 'Pipelines' },
];

const NEXT_LAYER = { L0: 'L1', L1: 'L2', L2: 'L3', L3: 'L4', L4: 'L4' };

export class LayeredMapSurface {
  #specs;
  #notify;
  #container;
  #activeScreenId;
  #selectedId;
  #showOutlines;
  #addModalOpen;
  #exportModal;
  #inspectorPanel;
  #hoveredNode;

  constructor(specRegistry, notify, _onInspect) {
    this.#specs = specRegistry;
    this.#notify = notify;
    this.#container = null;
    this.#activeScreenId = 'surface.today';
    this.#selectedId = 'surface.today';
    this.#showOutlines = true;
    this.#addModalOpen = false;
    this.#exportModal = null;
    this.#hoveredNode = null;
    this.#inspectorPanel = new SpecInspectorPanel(specRegistry, notify, (id) => {
      this.#selectComponent(id);
    });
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
    this.#hoveredNode = null;

    this.#ensureValidSelections();

    const root = el('section', { className: 'map-surface', dataset: { specId: 'surface.map' } }, [
      this.#renderTopBar(),
      el('div', { className: 'map-workbench' }, [
        this.#renderCanvasPane(),
        this.#renderDockedInspector(),
      ]),
    ]);

    if (this.#addModalOpen) {
      root.appendChild(this.#renderAddComponentModal());
    }
    if (this.#exportModal) {
      root.appendChild(this.#renderExportModal(this.#exportModal));
    }

    this.#container.appendChild(root);
  }

  #ensureValidSelections() {
    const screens = this.#availableScreens();
    if (!screens.some((s) => s.id === this.#activeScreenId) && screens.length > 0) {
      this.#activeScreenId = screens[0].id;
    }
    if (!this.#specs.find(this.#selectedId)) {
      this.#selectedId = this.#specs.find(this.#activeScreenId)
        ? this.#activeScreenId
        : 'shell.workspace';
    }
  }

  #availableScreens() {
    const out = [];
    const seen = new Set();
    for (const def of BUILTIN_SCREENS) {
      const spec = this.#specs.find(def.id);
      if (spec) {
        out.push({ id: spec.id, label: spec.label || def.fallbackLabel });
        seen.add(spec.id);
      }
    }
    for (const child of this.#specs.childrenOf('shell.workspace')) {
      if (child.layer === 'L1' && child.kind === 'surface' && child.id !== 'surface.map' && !seen.has(child.id)) {
        out.push({ id: child.id, label: child.label });
        seen.add(child.id);
      }
    }
    return out;
  }

  #selectComponent(specId) {
    if (!specId || !this.#specs.find(specId)) return;
    this.#selectedId = specId;
    const chain = this.#specs.ancestorsOf(specId);
    const owningScreen = chain.find((node) => node.layer === 'L1' && node.kind === 'surface' && node.id !== 'surface.map');
    if (owningScreen) {
      this.#activeScreenId = owningScreen.id;
    }
    this.render();
  }

  #renderTopBar() {
    const screens = this.#availableScreens();
    return el('div', { className: 'map-topbar', dataset: { specId: 'region.map.toolbar' } }, [
      el('div', { className: 'map-topbar-left' }, [
        el('h1', { className: 'surface-title', text: this.#specs.find('surface.map')?.label || 'Screen Map' }),
        el('div', { className: 'screen-switcher', role: 'tablist', ariaLabel: 'Screen blueprints' }, screens.map((screen) =>
          el('button', {
            type: 'button',
            role: 'tab',
            className: `screen-pill${this.#activeScreenId === screen.id ? ' active' : ''}`,
            text: screen.label,
            onClick: () => {
              this.#activeScreenId = screen.id;
              this.#selectedId = screen.id;
              this.render();
            },
          })
        )),
      ]),
      el('div', { className: 'surface-actions' }, [
        el('button', {
          type: 'button',
          className: `sm outline-toggle${this.#showOutlines ? ' active' : ''}`,
          text: this.#showOutlines ? 'Layer Outlines: On' : 'Layer Outlines: Off',
          onClick: () => {
            this.#showOutlines = !this.#showOutlines;
            this.render();
          },
        }),
        el('button', {
          type: 'button',
          className: 'primary sm',
          text: '+ Add Component',
          onClick: () => {
            this.#addModalOpen = true;
            this.render();
          },
        }),
        el('button', {
          type: 'button',
          className: 'sm',
          dataset: { specId: 'ctrl.map.exportMarkdown' },
          text: 'Export Map',
          onClick: () => this.#openMarkdownExport(),
        }),
        el('button', {
          type: 'button',
          className: 'danger sm',
          text: 'Reset',
          onClick: () => this.#safeRun(async () => {
            await this.#specs.reset();
            this.#selectedId = this.#activeScreenId;
            this.render();
            this.#notify('Screen map reset to defaults');
          }),
        }),
      ]),
    ]);
  }

  #renderCanvasPane() {
    const canvas = el('div', {
      className: `bp-canvas${this.#showOutlines ? ' show-outlines' : ''}`,
      dataset: { specId: 'region.map.matrix' },
    });

    canvas.addEventListener('mouseover', (ev) => {
      const target = ev.target?.closest?.('.bp-node');
      if (!target || !canvas.contains(target)) return;
      if (this.#hoveredNode && this.#hoveredNode !== target) {
        this.#hoveredNode.classList.remove('bp-hover');
      }
      this.#hoveredNode = target;
      this.#hoveredNode.classList.add('bp-hover');
    });

    canvas.addEventListener('mouseout', (ev) => {
      const next = ev.relatedTarget?.closest?.('.bp-node');
      if (this.#hoveredNode && next !== this.#hoveredNode) {
        this.#hoveredNode.classList.remove('bp-hover');
        this.#hoveredNode = next && canvas.contains(next) ? next : null;
        if (this.#hoveredNode) {
          this.#hoveredNode.classList.add('bp-hover');
        }
      }
    });

    const legend = el('div', { className: 'bp-canvas-bar' }, [
      el('span', { className: 'muted', text: 'Click any visible component to inspect its properties & actions' }),
      el('div', { className: 'bp-legend' }, [
        el('span', { className: 'bp-legend-dot l0', text: 'L0 Shell' }),
        el('span', { className: 'bp-legend-dot l1', text: 'L1 Screen' }),
        el('span', { className: 'bp-legend-dot l2', text: 'L2 Region' }),
        el('span', { className: 'bp-legend-dot l3', text: 'L3 Component' }),
        el('span', { className: 'bp-legend-dot l4', text: 'L4 Control' }),
      ]),
    ]);

    const shellFrame = this.#renderShellFrame();
    canvas.appendChild(shellFrame);

    return el('div', { className: 'bp-canvas-pane' }, [
      legend,
      canvas,
    ]);
  }

  #renderDockedInspector() {
    return el('aside', { className: 'map-inspector-dock' }, [
      el('div', { className: 'map-inspector-head' }, [
        el('strong', { text: 'Component Inspector' }),
        el('span', { className: 'dim mono', text: `v${this.#specs.getSnapshot().version || 1}` }),
      ]),
      this.#inspectorPanel.render(this.#selectedId, () => this.render()),
    ]);
  }

  #renderShellFrame() {
    const shellSpec = this.#specs.find('shell.workspace');
    const topbarNode = this.#renderMockTopbar();
    const screenNode = this.#renderActiveScreen();
    const knownShellChildren = new Set([
      'region.topbar',
      'surface.today',
      'surface.lists',
      'surface.search',
      'surface.pipelines',
      'surface.map',
      'surface.inspector',
    ]);
    const customShellChildren = this.#renderCustomChildren('shell.workspace', knownShellChildren);

    if (!shellSpec) {
      return el('div', { className: 'bp-window' }, [topbarNode, screenNode]);
    }

    return this.#bpNode('shell.workspace', 'bp-window', [
      topbarNode,
      el('div', { className: 'bp-window-body' }, [
        this.#renderMiniRail(),
        el('div', { className: 'bp-stage' }, [
          screenNode,
          customShellChildren,
        ]),
      ]),
    ]);
  }

  #renderMockTopbar() {
    const screens = this.#availableScreens();
    const knownTopbar = new Set(['ctrl.shell.inspectToggle']);
    return this.#bpNode('region.topbar', 'bp-topbar', [
      el('div', { className: 'bp-topbar-left' }, [
        el('div', { className: 'bp-dots' }, [
          el('span', { className: 'bp-dot red' }),
          el('span', { className: 'bp-dot amber' }),
          el('span', { className: 'bp-dot green' }),
        ]),
        el('span', { className: 'bp-brand', text: 'Matomeru' }),
        el('div', { className: 'bp-mini-tabs' }, screens.map((s) =>
          el('span', {
            className: `bp-mini-tab${this.#activeScreenId === s.id ? ' active' : ''}`,
            text: s.label,
            onClick: (ev) => {
              ev.stopPropagation();
              this.#activeScreenId = s.id;
              this.#selectedId = s.id;
              this.render();
            },
          })
        )),
      ]),
      el('div', { className: 'bp-topbar-right' }, [
        this.#bpNode('ctrl.shell.inspectToggle', 'bp-btn sm purple-tint', [
          this.#labelOf('ctrl.shell.inspectToggle', 'Inspect UI'),
        ]),
        this.#renderCustomChildren('region.topbar', knownTopbar),
      ]),
    ]);
  }

  #renderMiniRail() {
    const screens = this.#availableScreens();
    return el('div', { className: 'bp-mini-rail' }, screens.map((s) =>
      el('div', {
        className: `bp-rail-item${this.#activeScreenId === s.id ? ' active' : ''}`,
        title: `Switch to ${s.label} screen`,
        onClick: (ev) => {
          ev.stopPropagation();
          this.#activeScreenId = s.id;
          this.#selectedId = s.id;
          this.render();
        },
      }, [
        el('span', { className: 'bp-rail-dot' }),
        el('span', { text: s.label }),
      ])
    ));
  }

  #renderActiveScreen() {
    switch (this.#activeScreenId) {
      case 'surface.today':
        return this.#renderTodayScreen();
      case 'surface.lists':
        return this.#renderListsScreen();
      case 'surface.search':
        return this.#renderSearchScreen();
      case 'surface.pipelines':
        return this.#renderPipelinesScreen();
      default:
        return this.#renderGenericSurfaceScreen(this.#activeScreenId);
    }
  }

  #renderTodayScreen() {
    const knownSurface = new Set(['region.today.header', 'region.today.outline', 'region.today.pastDrawer']);
    const knownHeader = new Set(['ctrl.today.openPast', 'ctrl.today.retire']);
    const knownOutline = new Set(['ctrl.today.addTask', 'ctrl.today.addBlankRow', 'comp.today.taskRow']);
    const knownTaskRow = new Set(['comp.today.rolledPill', 'comp.today.stepRow', 'ctrl.steps.add', 'ctrl.today.archiveTask']);
    const knownStepRow = new Set(['ctrl.steps.assign', 'ctrl.steps.toggleAI']);
    const knownPastDrawer = new Set(['ctrl.today.rollover']);

    const headerRegion = this.#bpNode('region.today.header', 'bp-region bp-header-bar', [
      el('div', { className: 'bp-header-left' }, [
        el('strong', { className: 'bp-screen-title', text: this.#labelOf('surface.today', 'Today') }),
        el('span', { className: 'pill accent', text: 'Dec 17 · Resets 00:00' }),
        el('span', { className: 'pill', text: '3 open · 1 done' }),
      ]),
      el('div', { className: 'bp-header-actions' }, [
        this.#bpNode('ctrl.today.openPast', 'bp-btn sm', [
          this.#labelOf('ctrl.today.openPast', 'Past Lists & Rollover'),
        ]),
        this.#bpNode('ctrl.today.retire', 'bp-btn sm primary-tint', [
          this.#labelOf('ctrl.today.retire', 'Retire Today'),
        ]),
        this.#renderCustomChildren('region.today.header', knownHeader),
      ]),
    ]);

    const stepRow1 = this.#bpNode('comp.today.stepRow', 'bp-step-row', [
      el('span', { className: 'bp-check done', text: '✓' }),
      el('span', { className: 'bp-step-title done', text: 'Audit default component specs' }),
      this.#bpNode('ctrl.steps.assign', 'bp-chip', ['@fable']),
      this.#bpNode('ctrl.steps.toggleAI', 'bp-chip green-tint', ['AI ✓']),
      this.#renderCustomChildren('comp.today.stepRow', knownStepRow),
    ]);

    const stepRow2 = this.#bpNode('comp.today.stepRow', 'bp-step-row', [
      el('span', { className: 'bp-check', text: '' }),
      el('span', { className: 'bp-step-title', text: 'Review visual layout with owner' }),
      this.#bpNode('ctrl.steps.assign', 'bp-chip', ['@me']),
      this.#bpNode('ctrl.steps.toggleAI', 'bp-chip', ['Human']),
    ]);

    const expandedTaskRow = this.#bpNode('comp.today.taskRow', 'bp-task-card', [
      el('div', { className: 'bp-row-main' }, [
        el('span', { className: 'bp-check', text: '' }),
        el('span', { className: 'bp-row-title', text: 'Ship Visual Screen Map & Clean Inspector' }),
        el('span', { className: 'pill amber', text: 'high' }),
        this.#bpNode('comp.today.rolledPill', 'bp-chip cyan-tint', ['Rolled from Dec 16']),
        this.#bpNode('ctrl.today.archiveTask', 'bp-btn xs', [
          this.#labelOf('ctrl.today.archiveTask', 'Archive'),
        ]),
      ]),
      el('div', { className: 'bp-subtask-preview' }, [
        el('span', { className: 'bp-check sm', text: '' }),
        el('span', { className: 'muted', text: 'Wire single-target hover outlines & floating layer tags' }),
      ]),
      el('div', { className: 'bp-steps-drawer' }, [
        el('div', { className: 'bp-mini-label', text: 'Inline Steps (1/2)' }),
        stepRow1,
        stepRow2,
        this.#bpNode('ctrl.steps.add', 'bp-btn xs dashed', [
          this.#labelOf('ctrl.steps.add', '+ Add Step'),
        ]),
      ]),
      this.#renderCustomChildren('comp.today.taskRow', knownTaskRow),
    ]);

    const completedTaskRow = this.#bpNode('comp.today.taskRow', 'bp-task-card done', [
      el('div', { className: 'bp-row-main' }, [
        el('span', { className: 'bp-check done', text: '✓' }),
        el('span', { className: 'bp-row-title done', text: 'Verify AST & JS #private encapsulation gate' }),
        el('span', { className: 'pill green', text: 'done' }),
      ]),
    ]);

    const blankSpacerRow = this.#bpNode('ctrl.today.addBlankRow', 'bp-blank-spacer', [
      el('span', { className: 'bp-blank-line' }),
      el('span', { className: 'dim bp-blank-label', text: 'Blank visual spacer (preserved on Esc)' }),
      el('span', { className: 'bp-blank-line' }),
    ]);

    const outlineRegion = this.#bpNode('region.today.outline', 'bp-region bp-outline-region', [
      el('div', { className: 'bp-quick-add' }, [
        this.#bpNode('ctrl.today.addTask', 'bp-input-mock', [
          el('span', { className: 'dim', text: '+ Add a task to Today...' }),
        ]),
        this.#bpNode('ctrl.today.addBlankRow', 'bp-btn sm', [
          this.#labelOf('ctrl.today.addBlankRow', '+ Blank Line'),
        ]),
      ]),
      expandedTaskRow,
      blankSpacerRow,
      completedTaskRow,
      this.#renderCustomChildren('region.today.outline', knownOutline),
    ]);

    const pastDrawerRegion = this.#bpNode('region.today.pastDrawer', 'bp-region bp-past-drawer', [
      el('div', { className: 'bp-drawer-head' }, [
        el('strong', { text: this.#labelOf('region.today.pastDrawer', 'Past Lists & Rollover') }),
        el('span', { className: 'pill', text: 'Dec 16 · Retired' }),
      ]),
      el('div', { className: 'bp-past-row' }, [
        el('div', { className: 'bp-past-info' }, [
          el('span', { className: 'bp-row-title', text: 'Migrate checklist state pills' }),
          el('span', { className: 'dim', text: '1 open subtask · from Dec 16' }),
        ]),
        this.#bpNode('ctrl.today.rollover', 'bp-btn sm accent-tint', [
          this.#labelOf('ctrl.today.rollover', 'Roll Over to Today'),
        ]),
      ]),
      this.#renderCustomChildren('region.today.pastDrawer', knownPastDrawer),
    ]);

    return this.#bpNode('surface.today', 'bp-screen', [
      headerRegion,
      el('div', { className: 'bp-today-grid' }, [
        outlineRegion,
        pastDrawerRegion,
      ]),
      this.#renderCustomChildren('surface.today', knownSurface),
    ]);
  }

  #renderListsScreen() {
    const knownSurface = new Set(['region.lists.hub', 'region.lists.detail']);
    const knownHub = new Set(['ctrl.lists.create']);
    const knownDetail = new Set(['comp.lists.stateBar', 'comp.lists.itemRow', 'ctrl.lists.addItem']);

    const hubRegion = this.#bpNode('region.lists.hub', 'bp-region bp-lists-sidebar', [
      el('div', { className: 'bp-drawer-head' }, [
        el('strong', { text: 'Lists Hub' }),
        this.#bpNode('ctrl.lists.create', 'bp-btn xs primary-tint', [
          this.#labelOf('ctrl.lists.create', '+ New List'),
        ]),
      ]),
      el('div', { className: 'bp-mini-label', text: 'Pinned' }),
      el('div', { className: 'bp-hub-card' }, [
        el('strong', { text: 'Today' }),
        el('span', { className: 'dim', text: '3 open · 1 done' }),
      ]),
      el('div', { className: 'bp-mini-label', text: 'Agent Checklists' }),
      el('div', { className: 'bp-hub-card active' }, [
        el('strong', { text: 'Oncall Tasks' }),
        el('div', { className: 'bp-pill-row' }, [
          el('span', { className: 'pill', text: 'not_started' }),
          el('span', { className: 'pill accent', text: 'started' }),
          el('span', { className: 'pill red', text: 'blocked' }),
        ]),
      ]),
      el('div', { className: 'bp-mini-label', text: 'Saved Smart Lists' }),
      el('div', { className: 'bp-hub-card' }, [
        el('strong', { text: 'AI-Ready Steps' }),
        el('span', { className: 'dim', text: 'aiCapable: true · 4 items' }),
      ]),
      this.#renderCustomChildren('region.lists.hub', knownHub),
    ]);

    const stateBar = this.#bpNode('comp.lists.stateBar', 'bp-state-bar', [
      el('span', { className: 'pill', text: 'not_started · 2' }),
      el('span', { className: 'pill accent', text: 'started · 1' }),
      el('span', { className: 'pill green', text: 'completed · 3' }),
      el('span', { className: 'pill red', text: 'blocked · 1' }),
      el('span', { className: 'pill dashed', text: '+ Add State' }),
      this.#renderCustomChildren('comp.lists.stateBar', new Set()),
    ]);

    const item1 = this.#bpNode('comp.lists.itemRow', 'bp-list-item', [
      el('span', { className: 'pill accent', text: 'started' }),
      el('span', { className: 'bp-row-title', text: 'Check daemon memory watermark' }),
      el('span', { className: 'dim mono', text: '@fable' }),
      this.#renderCustomChildren('comp.lists.itemRow', new Set()),
    ]);

    const item2 = this.#bpNode('comp.lists.itemRow', 'bp-list-item', [
      el('span', { className: 'pill red', text: 'blocked' }),
      el('span', { className: 'bp-row-title', text: 'Rotate staging tunnel token' }),
      el('span', { className: 'dim mono', text: '@me' }),
    ]);

    const item3 = this.#bpNode('comp.lists.itemRow', 'bp-list-item done', [
      el('span', { className: 'pill green', text: 'completed' }),
      el('span', { className: 'bp-row-title done', text: 'Verify pre-commit secret audit' }),
      el('span', { className: 'dim mono', text: '@sol' }),
    ]);

    const detailRegion = this.#bpNode('region.lists.detail', 'bp-region bp-lists-detail', [
      el('div', { className: 'bp-header-bar compact' }, [
        el('div', { className: 'bp-header-left' }, [
          el('strong', { className: 'bp-screen-title', text: 'Oncall Tasks' }),
          el('span', { className: 'pill accent', text: 'List' }),
          el('span', { className: 'pill', text: 'Grouped' }),
          el('span', { className: 'pill', text: 'Kanban' }),
        ]),
        this.#bpNode('ctrl.lists.addItem', 'bp-btn sm primary-tint', [
          this.#labelOf('ctrl.lists.addItem', '+ Add Item'),
        ]),
      ]),
      stateBar,
      el('div', { className: 'bp-stack' }, [
        item1,
        el('div', { className: 'bp-blank-spacer static' }, [
          el('span', { className: 'bp-blank-line' }),
          el('span', { className: 'dim bp-blank-label', text: 'Blank spacer' }),
          el('span', { className: 'bp-blank-line' }),
        ]),
        item2,
        item3,
      ]),
      this.#renderCustomChildren('region.lists.detail', knownDetail),
    ]);

    return this.#bpNode('surface.lists', 'bp-screen', [
      el('div', { className: 'bp-lists-grid' }, [hubRegion, detailRegion]),
      this.#renderCustomChildren('surface.lists', knownSurface),
    ]);
  }

  #renderSearchScreen() {
    const knownSurface = new Set(['region.search.queryBar', 'region.search.facets', 'region.search.results']);
    const knownQueryBar = new Set(['ctrl.search.saveSmartList']);
    const knownResults = new Set(['comp.search.resultRow']);

    const queryBar = this.#bpNode('region.search.queryBar', 'bp-region bp-search-bar', [
      el('div', { className: 'bp-input-mock grow' }, [
        el('span', { className: 'dim', text: 'Search tasks, steps, checklists...' }),
      ]),
      el('span', { className: 'pill', text: 'Group: Status ▾' }),
      this.#bpNode('ctrl.search.saveSmartList', 'bp-btn sm primary-tint', [
        this.#labelOf('ctrl.search.saveSmartList', 'Save as Smart List'),
      ]),
      this.#renderCustomChildren('region.search.queryBar', knownQueryBar),
    ]);

    const facetsRegion = this.#bpNode('region.search.facets', 'bp-region bp-facet-panel', [
      el('div', { className: 'bp-facet-line' }, [
        el('span', { className: 'bp-facet-key', text: 'Status' }),
        el('span', { className: 'pill', text: 'open (5)' }),
        el('span', { className: 'pill accent', text: 'in_progress (2)' }),
        el('span', { className: 'pill', text: 'done (4)' }),
      ]),
      el('div', { className: 'bp-facet-line' }, [
        el('span', { className: 'bp-facet-key', text: 'Tag' }),
        el('span', { className: 'pill accent', text: 'oncall ×' }),
        el('span', { className: 'pill', text: 'webproto (3)' }),
        el('span', { className: 'pill', text: 'release (2)' }),
      ]),
      el('div', { className: 'bp-facet-line' }, [
        el('span', { className: 'bp-facet-key', text: 'Assignee' }),
        el('span', { className: 'pill', text: '@fable (3)' }),
        el('span', { className: 'pill', text: '@sol (2)' }),
        el('span', { className: 'pill', text: '@me (4)' }),
      ]),
      el('div', { className: 'bp-facet-line' }, [
        el('span', { className: 'bp-facet-key', text: 'AI / Kind' }),
        el('span', { className: 'pill green', text: 'AI ✓ (4)' }),
        el('span', { className: 'pill', text: 'task (4)' }),
        el('span', { className: 'pill', text: 'step (5)' }),
        el('span', { className: 'pill', text: 'item (3)' }),
      ]),
      this.#renderCustomChildren('region.search.facets', new Set()),
    ]);

    const resRow1 = this.#bpNode('comp.search.resultRow', 'bp-list-item', [
      el('span', { className: 'pill purple', text: 'step' }),
      el('span', { className: 'bp-row-title', text: 'Audit default component specs' }),
      el('span', { className: 'pill accent', text: 'in_progress' }),
      el('span', { className: 'pill green', text: 'AI ✓' }),
      el('span', { className: 'dim mono', text: '@fable' }),
      this.#renderCustomChildren('comp.search.resultRow', new Set()),
    ]);

    const resRow2 = this.#bpNode('comp.search.resultRow', 'bp-list-item', [
      el('span', { className: 'pill cyan', text: 'task' }),
      el('span', { className: 'bp-row-title', text: 'Ship Visual Screen Map & Clean Inspector' }),
      el('span', { className: 'pill', text: 'open' }),
      el('span', { className: 'dim mono', text: '@me' }),
    ]);

    const resultsRegion = this.#bpNode('region.search.results', 'bp-region bp-stack', [
      el('div', { className: 'bp-mini-label', text: 'In Progress · 1 match' }),
      resRow1,
      el('div', { className: 'bp-mini-label', text: 'Open · 1 match' }),
      resRow2,
      this.#renderCustomChildren('region.search.results', knownResults),
    ]);

    return this.#bpNode('surface.search', 'bp-screen', [
      queryBar,
      facetsRegion,
      resultsRegion,
      this.#renderCustomChildren('surface.search', knownSurface),
    ]);
  }

  #renderPipelinesScreen() {
    const knownSurface = new Set(['region.pipelines.stageFlow', 'region.pipelines.liveRuns']);
    const knownStageFlow = new Set(['ctrl.pipelines.addStage', 'ctrl.pipelines.run', 'comp.pipelines.stageCard']);
    const knownLiveRuns = new Set(['comp.pipelines.runCard']);

    const makeStageCard = (num, title, harness, model, gate, first) =>
      this.#bpNode('comp.pipelines.stageCard', 'bp-stage-card', [
        el('div', { className: 'bp-drawer-head' }, [
          el('span', { className: 'pill accent', text: `Stage ${num}` }),
          el('span', { className: 'dim mono', text: gate }),
        ]),
        el('strong', { text: title }),
        el('div', { className: 'bp-pill-row' }, [
          el('span', { className: 'pill purple', text: harness }),
          el('span', { className: 'pill', text: model }),
        ]),
        first ? this.#renderCustomChildren('comp.pipelines.stageCard', new Set()) : null,
      ]);

    const stageFlowRegion = this.#bpNode('region.pipelines.stageFlow', 'bp-region', [
      el('div', { className: 'bp-header-bar compact' }, [
        el('div', { className: 'bp-header-left' }, [
          el('strong', { className: 'bp-screen-title', text: 'Feature Delivery Pipeline' }),
          el('span', { className: 'pill accent', text: 'Configure' }),
          el('span', { className: 'pill', text: 'Live Runs' }),
        ]),
        el('div', { className: 'bp-header-actions' }, [
          this.#bpNode('ctrl.pipelines.addStage', 'bp-btn sm', [
            this.#labelOf('ctrl.pipelines.addStage', '+ Add Stage'),
          ]),
          this.#bpNode('ctrl.pipelines.run', 'bp-btn sm primary-tint', [
            this.#labelOf('ctrl.pipelines.run', '▶ Run Pipeline'),
          ]),
        ]),
      ]),
      el('div', { className: 'bp-stage-flow' }, [
        makeStageCard(1, 'Research', 'claude-fable', 'fable-5.2', 'gate: dossier', true),
        el('span', { className: 'bp-flow-arrow', text: '→' }),
        makeStageCard(2, 'Implement', 'claude-opus', 'opus-5.5', 'gate: tests', false),
        el('span', { className: 'bp-flow-arrow', text: '→' }),
        makeStageCard(3, 'Review', 'neon', 'antigravity', 'gate: approved', false),
      ]),
      this.#renderCustomChildren('region.pipelines.stageFlow', knownStageFlow),
    ]);

    const runCard = this.#bpNode('comp.pipelines.runCard', 'bp-run-card', [
      el('div', { className: 'bp-drawer-head' }, [
        el('div', { className: 'bp-header-left' }, [
          el('strong', { text: 'Run #42' }),
          el('span', { className: 'pill amber', text: 'running' }),
        ]),
        el('span', { className: 'dim mono', text: 'elapsed 1m 14s' }),
      ]),
      el('div', { className: 'bp-run-stepper' }, [
        el('span', { className: 'run-step-pill passed', text: '✓ Research · 18s' }),
        el('span', { className: 'bp-flow-arrow', text: '→' }),
        el('span', { className: 'run-step-pill running' }, [
          el('span', { className: 'pulse-dot' }),
          el('span', { text: 'Implement · 56s' }),
        ]),
        el('span', { className: 'bp-flow-arrow', text: '→' }),
        el('span', { className: 'run-step-pill', text: '○ Review · queued' }),
      ]),
      el('div', { className: 'bp-mini-log mono', text: '$ go test -race ./subsystems/webproto/...   PASS (0.8s)' }),
      this.#renderCustomChildren('comp.pipelines.runCard', new Set()),
    ]);

    const liveRunsRegion = this.#bpNode('region.pipelines.liveRuns', 'bp-region', [
      el('div', { className: 'bp-mini-label', text: 'Live Run Progress' }),
      runCard,
      this.#renderCustomChildren('region.pipelines.liveRuns', knownLiveRuns),
    ]);

    return this.#bpNode('surface.pipelines', 'bp-screen', [
      stageFlowRegion,
      liveRunsRegion,
      this.#renderCustomChildren('surface.pipelines', knownSurface),
    ]);
  }

  #renderGenericSurfaceScreen(surfaceId) {
    const spec = this.#specs.find(surfaceId);
    if (!spec) {
      return el('div', { className: 'panel muted', text: 'Select a screen to preview its blueprint.' });
    }
    return this.#bpNode(spec.id, 'bp-screen', [
      el('div', { className: 'bp-header-bar' }, [
        el('strong', { className: 'bp-screen-title', text: spec.label }),
        el('span', { className: 'pill purple', text: 'Custom Screen' }),
      ]),
      spec.description && el('div', { className: 'muted', text: spec.description }),
      this.#renderCustomChildren(spec.id, new Set()) || el('div', { className: 'panel muted', text: 'Use + Add Component to place regions and controls on this screen.' }),
    ]);
  }

  #bpNode(specId, className, children) {
    const spec = this.#specs.find(specId);
    if (!spec || spec.properties?.visible === false) {
      return null;
    }
    const isSelected = this.#selectedId === spec.id;
    const classes = [
      'bp-node',
      `bp-layer-${spec.layer}`,
      className,
      isSelected ? 'bp-selected' : '',
    ].filter(Boolean).join(' ');

    return el('div', {
      className: classes,
      dataset: {
        specId: spec.id,
        layer: spec.layer,
        tag: `${spec.label} · ${spec.layer}`,
      },
      onClick: (ev) => {
        ev.stopPropagation();
        this.#selectComponent(spec.id);
      },
    }, children);
  }

  #renderCustomChildren(parentId, knownChildIds) {
    const extras = this.#specs
      .childrenOf(parentId)
      .filter((child) => !knownChildIds.has(child.id) && child.properties?.visible !== false);
    if (extras.length === 0) return null;

    return el('div', { className: 'bp-custom-slot' }, extras.map((child) => {
      const kindClass = child.kind === 'control'
        ? 'bp-custom-btn'
        : child.kind === 'badge'
          ? 'bp-custom-badge'
          : 'bp-custom-box';
      const nested = this.#renderCustomChildren(child.id, new Set());
      return this.#bpNode(child.id, kindClass, [
        el('span', { className: `pill ${layerToneClass(child.layer)}`, text: child.layer }),
        el('span', { text: child.label }),
        nested,
      ]);
    }));
  }

  #labelOf(specId, fallback) {
    return this.#specs.find(specId)?.label || fallback;
  }

  #renderAddComponentModal() {
    const all = this.#specs.listAll();
    const defaultParent = this.#specs.find(this.#selectedId)?.id || this.#activeScreenId || 'shell.workspace';
    const parentSelect = el('select', {}, all.map((item) =>
      el('option', {
        value: item.id,
        text: `${item.layer} · ${item.label} (${item.id})`,
        selected: item.id === defaultParent,
      })
    ));
    const nameInput = el('input', { type: 'text', placeholder: 'e.g. Focus Banner or Quick Filter' });
    const kindSelect = el('select', {}, COMPONENT_KINDS.map((k) =>
      el('option', { value: k, text: k, selected: k === 'component' })
    ));
    const descInput = el('input', { type: 'text', placeholder: 'Optional short description...' });

    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#addModalOpen = false; this.render(); },
    }, [
      el('form', {
        className: 'modal-card',
        onClick: (ev) => ev.stopPropagation(),
        onSubmit: (ev) => {
          ev.preventDefault();
          const label = nameInput.value.trim();
          if (!label) return;
          const parentId = parentSelect.value;
          const parentSpec = this.#specs.find(parentId);
          const layer = NEXT_LAYER[parentSpec?.layer || 'L2'] || 'L4';
          const kind = kindSelect.value || 'component';
          const newId = makeUniqueElementId(parentId, kind, label, all);
          this.#safeRun(async () => {
            await this.#specs.addElement(parentId, {
              id: newId,
              parentId,
              layer,
              kind,
              label,
              description: descInput.value.trim(),
              properties: { visible: true, order: 99 },
              propTypes: { visible: 'bool', order: 'int' },
              behaviors: kind === 'control'
                ? [{ id: `${newId}.click`, label, trigger: 'click', controlFlow: [] }]
                : [],
            });
            this.#addModalOpen = false;
            this.#selectComponent(newId);
            this.#notify(`Added ${label}`);
          });
        },
      }, [
        el('h3', { text: 'Add Component to Screen' }),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Component Name' }), nameInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Place Inside' }), parentSelect]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Kind' }), kindSelect]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Description' }), descInput]),
        el('div', { className: 'surface-actions' }, [
          el('button', { type: 'submit', className: 'primary', text: 'Add Component' }),
          el('button', {
            type: 'button',
            className: 'ghost',
            text: 'Cancel',
            onClick: () => { this.#addModalOpen = false; this.render(); },
          }),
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
              text: 'Copy Markdown',
              onClick: async () => {
                if (navigator.clipboard) {
                  await navigator.clipboard.writeText(modal.content);
                  this.#notify('Copied map to clipboard');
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
      this.#exportModal = { title: 'Screen & Component Map (Markdown)', content: md };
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

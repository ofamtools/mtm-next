import { ApiClient } from './api_client.js';
import { SpecRegistry } from './spec_registry.js';
import { ControlFlowEngine } from './control_flow.js';
import { TodaySurface } from './surfaces_today.js';
import { ListsSurface } from './surfaces_lists.js';
import { SearchSurface } from './surfaces_search.js';
import { PipelineSurface } from './surfaces_pipelines.js';
import { LayeredMapSurface } from './surfaces_map.js';
import { InspectorDrawer } from './inspector_drawer.js';
import { el, clear } from './dom_helpers.js';

export class WorkspaceShell {
  #root;
  #api;
  #specs;
  #flow;
  #surfaces;
  #inspector;
  #activeSurfaceId;
  #theme;
  #stageNode;
  #inspectorNode;
  #navNode;
  #inspectBtn;
  #toastHost;

  constructor(rootElement) {
    this.#root = rootElement;
    this.#api = new ApiClient('/prototype/api');
    this.#flow = new ControlFlowEngine(this.#api);
    this.#api.setTraceSink(this.#flow);
    this.#specs = new SpecRegistry(this.#api);

    const notify = (message, tone = 'info') => this.#showToast(message, tone);
    const navigate = (surfaceId, params) => this.activateSurface(surfaceId, params);
    const inspect = (elementId) => this.#openInspectorOn(elementId);

    this.#surfaces = new Map([
      ['surface.today', new TodaySurface(this.#api, this.#specs, this.#flow, notify)],
      ['surface.lists', new ListsSurface(this.#api, this.#specs, this.#flow, notify, navigate)],
      ['surface.search', new SearchSurface(this.#api, this.#specs, this.#flow, notify)],
      ['surface.pipelines', new PipelineSurface(this.#api, this.#specs, this.#flow, notify)],
      ['surface.map', new LayeredMapSurface(this.#specs, notify, inspect)],
    ]);
    this.#inspector = new InspectorDrawer(this.#specs, this.#flow, notify);
    this.#activeSurfaceId = 'surface.today';
    this.#theme = 'dark';
    this.#stageNode = null;
    this.#inspectorNode = null;
    this.#navNode = null;
    this.#inspectBtn = null;
    this.#toastHost = null;

    this.#registerFlowHandlers();
  }

  async start() {
    this.#buildLayout();
    await this.#specs.load();
    const initialTheme = this.#specs.property('shell.workspace', 'theme', 'dark');
    this.#applyTheme(initialTheme === 'light' ? 'light' : 'dark');

    this.#specs.subscribe(() => {
      this.#renderNav();
      this.#renderActiveSurfaceOnly();
      this.#inspector.render();
    });

    this.#renderNav();
    this.#inspector.mount(this.#inspectorNode);
    const defaultSurface = this.#specs.property('shell.workspace', 'defaultSurface', 'surface.today');
    await this.activateSurface(defaultSurface || 'surface.today');

    document.addEventListener('keydown', (ev) => {
      if (ev.target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(ev.target.tagName)) return;
      if (ev.key === 'I' && ev.shiftKey) {
        this.#toggleInspector();
      }
    });
  }

  async activateSurface(surfaceId, params = null) {
    this.#activeSurfaceId = surfaceId;
    this.#renderNav();
    const surface = this.#surfaces.get(surfaceId);
    if (surface) {
      await surface.mount(this.#stageNode, params);
      return;
    }
    this.#renderCustomSurface(surfaceId);
  }

  #buildLayout() {
    clear(this.#root);
    this.#navNode = el('nav', { className: 'nav-tabs', ariaLabel: 'Workspace Navigation' });
    this.#inspectBtn = el('button', {
      type: 'button',
      className: 'inspect-toggle',
      dataset: { specId: 'ctrl.shell.inspectToggle' },
      text: 'Inspect UI',
      onClick: () => this.#toggleInspector(),
    });
    const themeBtn = el('button', {
      type: 'button',
      className: 'ghost sm',
      text: 'Theme',
      title: 'Toggle dark / light theme',
      onClick: () => this.#applyTheme(this.#theme === 'dark' ? 'light' : 'dark'),
    });

    const topbar = el('header', { className: 'topbar', dataset: { specId: 'region.topbar' } }, [
      el('div', { className: 'topbar-left' }, [
        el('div', { className: 'brand' }, [
          el('span', { className: 'brand-dot' }),
          el('span', { text: 'Matomeru Workspace' }),
        ]),
        this.#navNode,
      ]),
      el('div', { className: 'topbar-right' }, [
        themeBtn,
        this.#inspectBtn,
      ]),
    ]);

    this.#stageNode = el('main', { className: 'main-stage' });
    this.#inspectorNode = el('div');
    this.#toastHost = el('div', { className: 'toast-host' });

    const shell = el('div', { className: 'shell' }, [
      topbar,
      el('div', { className: 'workspace-body' }, [
        this.#stageNode,
        this.#inspectorNode,
      ]),
      this.#toastHost,
    ]);
    this.#root.appendChild(shell);
  }

  #renderNav() {
    if (!this.#navNode) return;
    clear(this.#navNode);
    const surfaces = this.#specs
      .childrenOf('shell.workspace')
      .filter((node) => node.layer === 'L1' && node.kind === 'surface' && node.properties?.visible !== false);

    for (const surf of surfaces) {
      this.#navNode.appendChild(el('button', {
        type: 'button',
        className: `nav-tab${this.#activeSurfaceId === surf.id ? ' active' : ''}`,
        dataset: { specId: surf.id },
        text: surf.label,
        onClick: () => {
          this.activateSurface(surf.id).catch((err) => this.#showToast(err.message, 'error'));
        },
      }));
    }
  }

  #renderActiveSurfaceOnly() {
    const surface = this.#surfaces.get(this.#activeSurfaceId);
    if (surface && typeof surface.render === 'function') {
      surface.render();
    } else {
      this.#renderCustomSurface(this.#activeSurfaceId);
    }
  }

  #renderCustomSurface(surfaceId) {
    if (!this.#stageNode) return;
    clear(this.#stageNode);
    const spec = this.#specs.find(surfaceId);
    if (!spec) {
      this.#stageNode.appendChild(el('div', { className: 'panel muted', text: `Surface "${surfaceId}" was removed.` }));
      return;
    }
    const children = this.#specs.childrenOf(spec.id);
    this.#stageNode.appendChild(el('section', { dataset: { specId: spec.id } }, [
      el('div', { className: 'surface-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('h1', { className: 'surface-title', text: spec.label }),
          el('span', { className: 'pill purple', text: 'Custom L1 Surface' }),
        ]),
      ]),
      el('div', { className: 'panel' }, [
        el('p', { className: 'muted', text: spec.description || 'Added dynamically via the Spec Inspector.' }),
        el('div', { className: 'spec-custom-slot' }, children.map((child) => el('button', {
          type: 'button',
          className: 'spec-custom-chip',
          dataset: { specId: child.id },
          text: `${child.layer} · ${child.label}`,
          onClick: () => {
            const beh = (child.behaviors || [])[0];
            if (beh) {
              this.#flow.executeBehavior(beh, { elementId: child.id }).catch((err) => this.#showToast(err.message, 'error'));
            }
          },
        }))),
      ]),
    ]));
  }

  #toggleInspector() {
    this.#inspector.toggle();
    this.#syncInspectButton();
  }

  #openInspectorOn(elementId) {
    this.#inspector.select(elementId);
    this.#syncInspectButton();
  }

  #syncInspectButton() {
    if (!this.#inspectBtn) return;
    const open = this.#inspector.isOpen();
    this.#inspectBtn.classList.toggle('active', open);
    this.#inspectBtn.textContent = open ? 'Inspecting UI ✓' : 'Inspect UI';
  }

  #applyTheme(theme) {
    this.#theme = theme;
    document.documentElement.dataset.theme = theme;
  }

  #showToast(message, tone = 'info') {
    if (!this.#toastHost) return;
    const toast = el('div', { className: `toast${tone === 'error' ? ' error' : ''}`, text: message });
    this.#toastHost.appendChild(toast);
    window.setTimeout(() => {
      toast.remove();
    }, 3200);
  }

  #registerFlowHandlers() {
    this.#flow.registerHandler('refreshSurface', async ([name]) => {
      const target = this.#surfaces.get(`surface.${name}`) || this.#surfaces.get(name);
      if (target && typeof target.refresh === 'function') {
        await target.refresh();
      }
    });
    this.#flow.registerHandler('openDrawer', async ([drawer]) => {
      if (drawer === 'pastLists') {
        const today = this.#surfaces.get('surface.today');
        if (today) await today.openPastDrawer();
      }
    });
    this.#flow.registerHandler('showToast', async ([msg]) => {
      this.#showToast(String(msg || 'Done'));
    });
    this.#flow.registerHandler('hydrateSpecRegistry', async () => {
      await this.#specs.load();
    });
    this.#flow.registerHandler('activateSurface', async ([surfaceId]) => {
      await this.activateSurface(String(surfaceId || 'surface.today'));
    });
    this.#flow.registerHandler('toggleInspectorMode', async () => {
      this.#toggleInspector();
    });
  }
}

const mountNode = document.getElementById('app');
if (mountNode) {
  const shell = new WorkspaceShell(mountNode);
  shell.start().catch((err) => {
    mountNode.textContent = `Workspace failed to boot: ${err.message}`;
  });
}

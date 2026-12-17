export class SpecRegistry {
  #spec;
  #listeners;
  #api;

  constructor(apiClient) {
    this.#api = apiClient;
    this.#spec = { version: 0, updatedAt: '', elements: [] };
    this.#listeners = new Set();
  }

  async load() {
    const snap = await this.#api.getSpec();
    this.#setSnapshot(snap);
    return this.getSnapshot();
  }

  getSnapshot() {
    return structuredClone(this.#spec);
  }

  listAll() {
    return structuredClone(this.#spec.elements || []);
  }

  find(id) {
    const found = (this.#spec.elements || []).find((el) => el.id === id);
    return found ? structuredClone(found) : null;
  }

  childrenOf(parentId) {
    return (this.#spec.elements || [])
      .filter((el) => el.parentId === parentId)
      .sort((a, b) => Number(a.properties?.order ?? 999) - Number(b.properties?.order ?? 999))
      .map((el) => structuredClone(el));
  }

  ancestorsOf(id) {
    const chain = [];
    let current = this.find(id);
    const seen = new Set();
    while (current && !seen.has(current.id)) {
      seen.add(current.id);
      chain.unshift(current);
      current = current.parentId ? this.find(current.parentId) : null;
    }
    return chain;
  }

  byLayer(layer) {
    return (this.#spec.elements || [])
      .filter((el) => el.layer === layer)
      .map((el) => structuredClone(el));
  }

  getTree() {
    const elements = this.listAll();
    const byId = new Map();
    for (const el of elements) {
      byId.set(el.id, { ...el, children: [] });
    }
    const roots = [];
    for (const node of byId.values()) {
      if (node.parentId && byId.has(node.parentId)) {
        byId.get(node.parentId).children.push(node);
      } else {
        roots.push(node);
      }
    }
    return roots;
  }

  isVisible(id) {
    const el = this.find(id);
    if (!el) return true;
    return el.properties?.visible !== false;
  }

  property(id, key, fallback = undefined) {
    const el = this.find(id);
    if (!el || !el.properties || !(key in el.properties)) {
      return fallback;
    }
    return el.properties[key];
  }

  async updateElement(id, patch) {
    const snap = await this.#api.updateSpecElement(id, patch);
    this.#setSnapshot(snap);
    return this.getSnapshot();
  }

  async addElement(parentId, spec) {
    const snap = await this.#api.addSpecElement(parentId, spec);
    this.#setSnapshot(snap);
    return this.getSnapshot();
  }

  async removeElement(id) {
    const snap = await this.#api.removeSpecElement(id);
    this.#setSnapshot(snap);
    return this.getSnapshot();
  }

  async reset() {
    const snap = await this.#api.resetSpec();
    this.#setSnapshot(snap);
    return this.getSnapshot();
  }

  exportMarkdown() {
    return this.#api.exportSpecMarkdown();
  }

  subscribe(listener) {
    this.#listeners.add(listener);
    return () => {
      this.#listeners.delete(listener);
    };
  }

  #setSnapshot(snap) {
    this.#spec = snap && Array.isArray(snap.elements)
      ? structuredClone(snap)
      : { version: 0, updatedAt: '', elements: [] };
    for (const fn of this.#listeners) {
      fn(this.getSnapshot());
    }
  }
}

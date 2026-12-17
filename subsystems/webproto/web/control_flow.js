export class ControlFlowEngine {
  #api;
  #handlers;
  #trace;
  #listeners;
  #seq;

  constructor(apiClient) {
    this.#api = apiClient;
    this.#handlers = new Map();
    this.#trace = [];
    this.#listeners = new Set();
    this.#seq = 0;
  }

  registerHandler(name, fn) {
    this.#handlers.set(name, fn);
  }

  recordApiCall(entry) {
    this.#pushTrace({
      kind: 'api',
      method: entry.method,
      path: entry.path,
      status: entry.status,
      durationMs: entry.durationMs,
      detail: entry.payload ? JSON.stringify(entry.payload) : '',
    });
  }

  recordStep(step, meta = {}) {
    this.#pushTrace({
      kind: 'flow',
      step,
      elementId: meta.elementId || '',
      trigger: meta.trigger || '',
      detail: meta.detail || '',
    });
  }

  async executeBehavior(behaviorSpec, context = {}) {
    if (!behaviorSpec) return null;
    let apiResult = null;
    const steps = Array.isArray(behaviorSpec.controlFlow) ? behaviorSpec.controlFlow : [];
    const meta = {
      elementId: context.elementId || '',
      trigger: behaviorSpec.trigger || '',
    };

    if (steps.length === 0 && behaviorSpec.apiCall) {
      apiResult = await this.#runApiSpec(behaviorSpec.apiCall, context);
      return apiResult;
    }

    for (const rawStep of steps) {
      const stepText = String(rawStep || '').trim();
      if (!stepText) continue;
      this.recordStep(stepText, meta);
      const parsed = this.#parseCall(stepText);
      if (!parsed) continue;
      if (parsed.name === 'callApi' && behaviorSpec.apiCall) {
        apiResult = await this.#runApiSpec(behaviorSpec.apiCall, context);
        continue;
      }
      const handler = this.#handlers.get(parsed.name);
      if (handler) {
        await handler(parsed.args, { ...context, apiResult });
      }
    }
    return apiResult;
  }

  getTrace() {
    return structuredClone(this.#trace);
  }

  clearTrace() {
    this.#trace = [];
    this.#notify();
  }

  subscribe(listener) {
    this.#listeners.add(listener);
    return () => {
      this.#listeners.delete(listener);
    };
  }

  async #runApiSpec(apiCall, context) {
    const path = this.#interpolatePath(apiCall.path, context.params || {});
    let payload;
    if (context.payload !== undefined) {
      payload = context.payload;
    } else if (apiCall.payloadTemplate && Object.keys(apiCall.payloadTemplate).length > 0) {
      payload = this.#interpolateObject(apiCall.payloadTemplate, context.values || {});
    }
    return this.#api.request(apiCall.method || 'GET', path, payload);
  }

  #interpolatePath(path, params) {
    return String(path || '').replace(/\{([^}]+)\}/g, (_, key) => {
      return encodeURIComponent(params[key] ?? '');
    });
  }

  #interpolateObject(template, values) {
    const out = {};
    for (const [k, v] of Object.entries(template)) {
      if (typeof v === 'string') {
        const match = v.match(/^\{\{([^}]+)\}\}$/);
        if (match && match[1] in values) {
          out[k] = values[match[1]];
          continue;
        }
      }
      out[k] = v;
    }
    return out;
  }

  #parseCall(stepText) {
    const match = stepText.match(/^([a-zA-Z0-9_]+)\((.*)\)$/);
    if (!match) return null;
    const name = match[1];
    const argStr = match[2].trim();
    if (!argStr) return { name, args: [] };
    try {
      const parsed = JSON.parse(`[${argStr}]`);
      return { name, args: parsed };
    } catch {
      return { name, args: [argStr.replace(/^['"]|['"]$/g, '')] };
    }
  }

  #pushTrace(entry) {
    this.#seq += 1;
    this.#trace.unshift({
      id: `cf-${String(this.#seq).padStart(4, '0')}`,
      timestamp: new Date().toLocaleTimeString(),
      ...entry,
    });
    if (this.#trace.length > 60) {
      this.#trace.length = 60;
    }
    this.#notify();
  }

  #notify() {
    const snap = this.getTrace();
    for (const fn of this.#listeners) {
      fn(snap);
    }
  }
}

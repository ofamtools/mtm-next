export class ApiClient {
  #baseUrl;
  #traceSink;

  constructor(baseUrl = '/prototype/api', traceSink = null) {
    this.#baseUrl = baseUrl.replace(/\/$/, '');
    this.#traceSink = traceSink;
  }

  setTraceSink(sink) {
    this.#traceSink = sink;
  }

  async request(method, path, body = undefined) {
    const normalizedPath = path.startsWith('/prototype/api')
      ? path
      : `${this.#baseUrl}${path.startsWith('/') ? path : `/${path}`}`;
    const started = performance.now();
    const init = {
      method,
      headers: { Accept: 'application/json' },
    };
    if (body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(body);
    }
    const response = await fetch(normalizedPath, init);
    const durationMs = Math.round(performance.now() - started);
    const contentType = response.headers.get('content-type') || '';
    const data = contentType.includes('application/json')
      ? await response.json()
      : await response.text();

    if (this.#traceSink && typeof this.#traceSink.recordApiCall === 'function') {
      this.#traceSink.recordApiCall({
        method,
        path: normalizedPath,
        status: response.status,
        durationMs,
        payload: body,
      });
    }

    if (!response.ok) {
      const message =
        typeof data === 'object' && data && data.error
          ? data.error
          : `Request failed (${response.status})`;
      throw new Error(message);
    }
    return data;
  }

  // Today & Tasks
  getToday() { return this.request('GET', '/today'); }
  addTodayTask(payload) { return this.request('POST', '/today/tasks', payload); }
  retireToday() { return this.request('POST', '/today/retire', {}); }
  getPastBuckets() { return this.request('GET', '/today/past'); }
  rolloverToday(payload) { return this.request('POST', '/today/rollover', payload); }
  updateTask(id, patch) { return this.request('PATCH', `/tasks/${encodeURIComponent(id)}`, patch); }
  archiveTask(id) { return this.request('POST', `/tasks/${encodeURIComponent(id)}/archive`, {}); }

  // Steps
  listSteps(taskId) { return this.request('GET', `/tasks/${encodeURIComponent(taskId)}/steps`); }
  addStep(taskId, payload) { return this.request('POST', `/tasks/${encodeURIComponent(taskId)}/steps`, payload); }
  toggleStepAI(stepId) { return this.request('POST', `/steps/${encodeURIComponent(stepId)}/toggle-ai`, {}); }
  updateStep(stepId, patch) { return this.request('PATCH', `/steps/${encodeURIComponent(stepId)}`, patch); }
  archiveStep(stepId) { return this.request('POST', `/steps/${encodeURIComponent(stepId)}/archive`, {}); }

  // Lists / Checklists / Smart Lists
  getLists() { return this.request('GET', '/lists'); }
  createList(payload) { return this.request('POST', '/lists', payload); }
  getList(id) { return this.request('GET', `/lists/${encodeURIComponent(id)}`); }
  addListItem(listId, payload) { return this.request('POST', `/lists/${encodeURIComponent(listId)}/items`, payload); }
  updateListItem(listId, itemId, patch) {
    return this.request('PATCH', `/lists/${encodeURIComponent(listId)}/items/${encodeURIComponent(itemId)}`, patch);
  }
  updateListStates(listId, payload) {
    return this.request('PATCH', `/lists/${encodeURIComponent(listId)}/states`, payload);
  }

  // Search & Facets
  search(params = {}) {
    const qs = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
      if (value !== undefined && value !== null && String(value).trim() !== '') {
        qs.set(key, String(value));
      }
    }
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    return this.request('GET', `/search${suffix}`);
  }

  // Pipelines & Runs
  listPipelines() { return this.request('GET', '/pipelines'); }
  updatePipeline(id, patch) { return this.request('PATCH', `/pipelines/${encodeURIComponent(id)}`, patch); }
  addStage(pipelineId, payload) { return this.request('POST', `/pipelines/${encodeURIComponent(pipelineId)}/stages`, payload); }
  startPipelineRun(pipelineId, payload = {}) {
    return this.request('POST', `/pipelines/${encodeURIComponent(pipelineId)}/run`, payload);
  }
  listPipelineRuns() { return this.request('GET', '/pipelines/runs'); }
  getPipelineRun(runId) { return this.request('GET', `/pipelines/runs/${encodeURIComponent(runId)}`); }

  // Spec & Layered Map
  getSpec() { return this.request('GET', '/spec'); }
  updateSpecElement(id, patch) { return this.request('PUT', `/spec/elements/${encodeURIComponent(id)}`, patch); }
  addSpecElement(parentId, element) {
    return this.request('POST', '/spec/elements', { parentId, element });
  }
  removeSpecElement(id) { return this.request('DELETE', `/spec/elements/${encodeURIComponent(id)}`); }
  resetSpec() { return this.request('POST', '/spec/reset', {}); }
  exportSpecMarkdown() { return this.request('GET', '/spec/map.md'); }
}

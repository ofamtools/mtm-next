import { el, clear, formatDuration } from './dom_helpers.js';

export class PipelineSurface {
  #api;
  #specs;
  #flow;
  #notify;
  #container;
  #mode;
  #pipelines;
  #runs;
  #selectedPipelineId;
  #selectedStageId;
  #expandedRunStageKey;
  #addStageOpen;

  constructor(apiClient, specRegistry, controlFlow, notify) {
    this.#api = apiClient;
    this.#specs = specRegistry;
    this.#flow = controlFlow;
    this.#notify = notify;
    this.#container = null;
    this.#mode = 'configure';
    this.#pipelines = [];
    this.#runs = [];
    this.#selectedPipelineId = null;
    this.#selectedStageId = null;
    this.#expandedRunStageKey = null;
    this.#addStageOpen = false;
  }

  async mount(container) {
    this.#container = container;
    this.#mode = this.#specs.property('surface.pipelines', 'defaultMode', 'configure') || 'configure';
    await this.refresh();
  }

  async refresh() {
    this.#flow.recordStep('refreshSurface("pipelines")', { elementId: 'surface.pipelines' });
    const [pipesRes, runsRes] = await Promise.all([
      this.#api.listPipelines(),
      this.#api.listPipelineRuns(),
    ]);
    this.#pipelines = pipesRes.pipelines || [];
    this.#runs = runsRes.runs || [];
    if (!this.#selectedPipelineId || !this.#pipelines.some((p) => p.id === this.#selectedPipelineId)) {
      this.#selectedPipelineId = this.#pipelines[0]?.id || null;
    }
    const activePipe = this.#activePipeline();
    if (activePipe && (!this.#selectedStageId || !activePipe.stages.some((s) => s.id === this.#selectedStageId))) {
      this.#selectedStageId = activePipe.stages?.[0]?.id || null;
    }
    this.render();
  }

  render() {
    if (!this.#container) return;
    clear(this.#container);

    const activePipe = this.#activePipeline();
    const root = el('section', { dataset: { specId: 'surface.pipelines' } }, [
      el('div', { className: 'surface-header' }, [
        el('div', { className: 'surface-title-group' }, [
          el('h1', { className: 'surface-title', text: this.#specs.find('surface.pipelines')?.label || 'Pipelines' }),
          el('div', { className: 'surface-actions' }, [
            el('button', {
              type: 'button',
              className: `sm${this.#mode === 'configure' ? ' primary' : ''}`,
              text: 'Configure',
              onClick: () => { this.#mode = 'configure'; this.render(); },
            }),
            el('button', {
              type: 'button',
              className: `sm${this.#mode === 'runs' ? ' primary' : ''}`,
              text: `Live Runs (${this.#runs.length})`,
              onClick: () => { this.#mode = 'runs'; this.render(); },
            }),
          ]),
        ]),
        el('div', { className: 'surface-actions' }, [
          activePipe && el('button', {
            type: 'button',
            dataset: { specId: 'ctrl.pipelines.addStage' },
            text: '+ Add Stage',
            onClick: () => { this.#addStageOpen = !this.#addStageOpen; this.render(); },
          }),
          activePipe && el('button', {
            type: 'button',
            className: 'primary',
            dataset: { specId: 'ctrl.pipelines.run' },
            text: '▶ Run Pipeline',
            onClick: () => this.#safeRun(async () => {
              this.#flow.recordStep('callApi("POST", "/prototype/api/pipelines/{id}/run")', { elementId: 'ctrl.pipelines.run' });
              const run = await this.#api.startPipelineRun(activePipe.id, { trigger: 'manual' });
              this.#mode = 'runs';
              if (run.stages?.[run.activeStageIndex]) {
                this.#expandedRunStageKey = `${run.id}:${run.stages[run.activeStageIndex].stageId}`;
              }
              await this.refresh();
              this.#notify(`Started run ${run.id} for "${activePipe.title}"`);
            }),
          }),
        ]),
      ]),
    ]);

    if (this.#mode === 'runs') {
      root.appendChild(this.#renderLiveRuns());
    } else {
      root.appendChild(this.#renderConfigure(activePipe));
    }

    if (this.#addStageOpen && activePipe) {
      root.appendChild(this.#renderAddStageModal(activePipe));
    }
    this.#container.appendChild(root);
  }

  #renderConfigure(activePipe) {
    const wrap = el('div', { dataset: { specId: 'region.pipelines.stageFlow' } });
    if (this.#pipelines.length > 1) {
      wrap.appendChild(el('div', { className: 'active-chips' }, this.#pipelines.map((pipe) => el('button', {
        type: 'button',
        className: `pill clickable${pipe.id === this.#selectedPipelineId ? ' accent' : ''}`,
        text: pipe.title,
        onClick: () => {
          this.#selectedPipelineId = pipe.id;
          this.#selectedStageId = pipe.stages?.[0]?.id || null;
          this.render();
        },
      }))));
    }

    if (!activePipe) {
      wrap.appendChild(el('div', { className: 'panel muted', text: 'No pipelines configured.' }));
      return wrap;
    }

    wrap.appendChild(el('div', { className: 'muted', text: activePipe.description || '' }));

    const stages = activePipe.stages || [];
    const flowRow = el('div', { className: 'pipeline-flow' });
    stages.forEach((stage, idx) => {
      if (idx > 0) {
        flowRow.appendChild(el('div', { className: 'stage-arrow', text: '→' }));
      }
      flowRow.appendChild(el('div', {
        className: `stage-card${stage.id === this.#selectedStageId ? ' selected' : ''}`,
        dataset: { specId: 'comp.pipelines.stageCard', stageId: stage.id },
        onClick: () => {
          this.#selectedStageId = stage.id;
          this.render();
        },
      }, [
        el('div', { className: 'task-row-main' }, [
          el('span', { className: 'pill accent', text: `Stage ${idx + 1}` }),
          el('strong', { text: stage.name }),
        ]),
        el('div', { className: 'row-meta' }, [
          el('span', { className: 'pill cyan', text: stage.harness || 'default' }),
          el('span', { className: 'pill purple', text: stage.model || 'inherit' }),
        ]),
        stage.gate && el('div', { className: 'mono muted', text: `Gate: ${stage.gate}` }),
        el('div', { className: 'surface-actions' }, [
          idx > 0 && el('button', {
            type: 'button',
            className: 'ghost sm',
            text: '←',
            title: 'Move stage left',
            onClick: (ev) => {
              ev.stopPropagation();
              this.#reorderStage(activePipe, idx, idx - 1);
            },
          }),
          idx < stages.length - 1 && el('button', {
            type: 'button',
            className: 'ghost sm',
            text: '→',
            title: 'Move stage right',
            onClick: (ev) => {
              ev.stopPropagation();
              this.#reorderStage(activePipe, idx, idx + 1);
            },
          }),
        ]),
      ]));
    });
    wrap.appendChild(flowRow);

    const selected = stages.find((s) => s.id === this.#selectedStageId);
    if (selected) {
      wrap.appendChild(this.#renderStageEditor(activePipe, selected));
    }
    return wrap;
  }

  #renderStageEditor(pipe, stage) {
    const nameInput = el('input', { type: 'text', value: stage.name || '' });
    const harnessInput = el('input', { type: 'text', value: stage.harness || '' });
    const modelInput = el('input', { type: 'text', value: stage.model || '' });
    const contextInput = el('input', { type: 'text', value: stage.contextPreset || '' });
    const gateInput = el('input', { type: 'text', value: stage.gate || '' });
    const promptInput = el('textarea', { rows: 3 }, stage.prompt || '');

    return el('form', {
      className: 'stage-editor-panel',
      onSubmit: (ev) => {
        ev.preventDefault();
        const updatedStages = (pipe.stages || []).map((st) =>
          st.id === stage.id
            ? {
                ...st,
                name: nameInput.value.trim() || st.name,
                harness: harnessInput.value.trim(),
                model: modelInput.value.trim(),
                contextPreset: contextInput.value.trim(),
                gate: gateInput.value.trim(),
                prompt: promptInput.value,
              }
            : st
        );
        this.#safeRun(async () => {
          await this.#api.updatePipeline(pipe.id, { stages: updatedStages });
          await this.refresh();
          this.#notify(`Saved stage "${nameInput.value.trim()}"`);
        });
      },
    }, [
      el('div', { className: 'field-stack' }, [el('label', { text: 'Stage Name' }), nameInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Harness' }), harnessInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Model' }), modelInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Context Preset' }), contextInput]),
      el('div', { className: 'field-stack' }, [el('label', { text: 'Gate' }), gateInput]),
      el('div', { className: 'field-stack full-span' }, [el('label', { text: 'Stage Prompt' }), promptInput]),
      el('div', { className: 'surface-actions full-span' }, [
        el('button', { type: 'submit', className: 'primary', text: 'Save Stage Changes' }),
      ]),
    ]);
  }

  #renderLiveRuns() {
    const wrap = el('div', { dataset: { specId: 'region.pipelines.liveRuns' } });
    wrap.appendChild(el('div', { className: 'surface-actions', style: 'margin-bottom: 12px;' }, [
      el('button', {
        type: 'button',
        className: 'sm',
        text: '↻ Refresh Runs',
        onClick: () => this.#safeRun(() => this.refresh()),
      }),
    ]));

    if (this.#runs.length === 0) {
      wrap.appendChild(el('div', { className: 'panel muted', text: 'No runs recorded yet. Click ▶ Run Pipeline to start one.' }));
      return wrap;
    }

    for (const run of this.#runs) {
      const badgeTone = run.status === 'passed'
        ? 'green'
        : run.status === 'failed'
          ? 'red'
          : 'amber';

      const card = el('div', { className: 'run-card', dataset: { specId: 'comp.pipelines.runCard', runId: run.id } }, [
        el('div', { className: 'surface-header' }, [
          el('div', { className: 'surface-title-group' }, [
            el('strong', { text: run.pipelineTitle || run.pipelineId }),
            el('span', { className: 'mono muted', text: run.id }),
            el('span', { className: `pill ${badgeTone}`, text: run.status }),
          ]),
          el('div', { className: 'row-meta' }, [
            el('span', { className: 'pill', text: `Elapsed ${formatDuration(run.elapsedMs)}` }),
            run.trigger && el('span', { className: 'pill', text: `trigger: ${run.trigger}` }),
          ]),
        ]),
      ]);

      const stepper = el('div', { className: 'run-stepper' });
      let expandedStage = null;
      (run.stages || []).forEach((st, idx) => {
        if (idx > 0) stepper.appendChild(el('span', { className: 'dim', text: '→' }));
        const key = `${run.id}:${st.stageId}`;
        if (this.#expandedRunStageKey === key) expandedStage = st;
        const icon = st.status === 'passed' ? '✓' : st.status === 'failed' ? '✕' : st.status === 'running' ? '' : '○';
        stepper.appendChild(el('button', {
          type: 'button',
          className: `run-step-pill ${st.status}`,
          onClick: () => this.#safeRun(async () => {
            this.#expandedRunStageKey = this.#expandedRunStageKey === key ? null : key;
            const fresh = await this.#api.getPipelineRun(run.id);
            this.#runs = this.#runs.map((r) => (r.id === fresh.id ? fresh : r));
            this.render();
          }),
        }, [
          st.status === 'running' ? el('span', { className: 'pulse-dot' }) : el('span', { text: icon }),
          el('span', { text: st.name }),
          el('span', { className: 'mono dim', text: formatDuration(st.elapsedMs) }),
        ]));
      });
      card.appendChild(stepper);

      if (expandedStage) {
        card.appendChild(el('div', { className: 'log-pane' }, [
          `[${expandedStage.name}] (${expandedStage.harness || 'harness'} / ${expandedStage.model || 'model'}) — ${expandedStage.status}\n`,
          expandedStage.summary ? `Summary: ${expandedStage.summary}\n\n` : '',
          expandedStage.output || 'Waiting for stage output...',
        ].join('')));
      }
      wrap.appendChild(card);
    }
    return wrap;
  }

  #renderAddStageModal(pipe) {
    const nameInput = el('input', { type: 'text', placeholder: 'e.g. Adversarial Review' });
    const harnessInput = el('input', { type: 'text', value: 'claude-fable' });
    const modelInput = el('input', { type: 'text', value: 'inherit' });
    const contextInput = el('input', { type: 'text', value: 'diff-and-tests' });
    const gateInput = el('input', { type: 'text', value: 'tests-green' });
    const promptInput = el('textarea', { rows: 3, placeholder: 'Instructions for this stage...' });

    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#addStageOpen = false; this.render(); },
    }, [
      el('form', {
        className: 'modal-card',
        onClick: (ev) => ev.stopPropagation(),
        onSubmit: (ev) => {
          ev.preventDefault();
          if (!nameInput.value.trim()) return;
          this.#safeRun(async () => {
            await this.#api.addStage(pipe.id, {
              name: nameInput.value.trim(),
              harness: harnessInput.value.trim(),
              model: modelInput.value.trim(),
              contextPreset: contextInput.value.trim(),
              gate: gateInput.value.trim(),
              prompt: promptInput.value.trim(),
            });
            this.#addStageOpen = false;
            await this.refresh();
            this.#notify(`Added stage "${nameInput.value.trim()}"`);
          });
        },
      }, [
        el('h3', { text: `Add Stage to "${pipe.title}"` }),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Name' }), nameInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Harness' }), harnessInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Model' }), modelInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Context Preset' }), contextInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Gate' }), gateInput]),
        el('div', { className: 'field-stack' }, [el('label', { text: 'Prompt' }), promptInput]),
        el('div', { className: 'surface-actions' }, [
          el('button', { type: 'submit', className: 'primary', text: 'Add Stage' }),
          el('button', { type: 'button', className: 'ghost', text: 'Cancel', onClick: () => { this.#addStageOpen = false; this.render(); } }),
        ]),
      ]),
    ]);
  }

  #reorderStage(pipe, fromIdx, toIdx) {
    const next = [...(pipe.stages || [])];
    const [moved] = next.splice(fromIdx, 1);
    next.splice(toIdx, 0, moved);
    const ordered = next.map((st, i) => ({ ...st, order: i + 1 }));
    this.#safeRun(async () => {
      await this.#api.updatePipeline(pipe.id, { stages: ordered });
      await this.refresh();
    });
  }

  #activePipeline() {
    return this.#pipelines.find((p) => p.id === this.#selectedPipelineId) || null;
  }

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'Pipeline operation failed', 'error');
    }
  }
}

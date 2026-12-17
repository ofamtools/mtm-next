import { el, clear, renderDynamicChildren } from './dom_helpers.js';

const KNOWN_TODAY_HEADER = new Set(['ctrl.today.retire', 'ctrl.today.openPast']);
const KNOWN_TODAY_OUTLINE = new Set(['comp.today.taskRow', 'ctrl.today.addTask', 'ctrl.today.addBlankRow']);

export class TodaySurface {
  #api;
  #specs;
  #flow;
  #notify;
  #container;
  #bucket;
  #pastBuckets;
  #pastDrawerOpen;
  #peekOrigin;
  #subtaskParentId;
  #openStepFormTaskId;

  constructor(apiClient, specRegistry, controlFlow, notify) {
    this.#api = apiClient;
    this.#specs = specRegistry;
    this.#flow = controlFlow;
    this.#notify = notify;
    this.#container = null;
    this.#bucket = null;
    this.#pastBuckets = [];
    this.#pastDrawerOpen = false;
    this.#peekOrigin = null;
    this.#subtaskParentId = null;
    this.#openStepFormTaskId = null;
  }

  async mount(container) {
    this.#container = container;
    await this.refresh();
  }

  async refresh() {
    this.#flow.recordStep('refreshSurface("today")', { elementId: 'surface.today' });
    this.#bucket = await this.#api.getToday();
    if (this.#pastDrawerOpen) {
      const past = await this.#api.getPastBuckets();
      this.#pastBuckets = past.buckets || [];
    }
    this.render();
  }

  async openPastDrawer() {
    this.#flow.recordStep('openDrawer("pastLists")', { elementId: 'region.today.pastDrawer' });
    const past = await this.#api.getPastBuckets();
    this.#pastBuckets = past.buckets || [];
    this.#pastDrawerOpen = true;
    this.render();
  }

  render() {
    if (!this.#container) return;
    clear(this.#container);

    const bucket = this.#bucket;
    const root = el('section', { dataset: { specId: 'surface.today' } });
    if (!bucket) {
      root.appendChild(el('div', { className: 'panel muted', text: 'Loading Today...' }));
      this.#container.appendChild(root);
      return;
    }

    if (this.#specs.isVisible('region.today.header')) {
      root.appendChild(this.#renderHeader(bucket));
    }
    if (this.#specs.isVisible('region.today.outline')) {
      root.appendChild(this.#renderOutline(bucket));
    }
    if (this.#pastDrawerOpen && this.#specs.isVisible('region.today.pastDrawer')) {
      root.appendChild(this.#renderPastDrawer());
    }
    if (this.#peekOrigin) {
      root.appendChild(this.#renderProvenanceModal(this.#peekOrigin));
    }
    this.#container.appendChild(root);
  }

  #renderHeader(bucket) {
    const surfaceSpec = this.#specs.find('surface.today');
    const eodHour = Number(this.#specs.property('surface.today', 'eodHour', bucket.eodHour ?? 0));
    const eodLabel = `Resets at ${String(eodHour).padStart(2, '0')}:00`;
    const pastLabel = this.#specs.find('ctrl.today.openPast')?.label || 'Past Lists & Rollover';
    const retireLabel = this.#specs.find('ctrl.today.retire')?.label || 'Retire Today / Start Fresh';

    const header = el('div', { className: 'surface-header', dataset: { specId: 'region.today.header' } }, [
      el('div', { className: 'surface-title-group' }, [
        el('h1', { className: 'surface-title', text: surfaceSpec?.label || 'Today' }),
        el('span', { className: 'pill accent', text: bucket.date || 'Active Day' }),
        el('span', { className: 'pill', text: eodLabel }),
        el('span', { className: 'pill green', text: `${bucket.openCount} open · ${bucket.doneCount} done` }),
      ]),
      el('div', { className: 'surface-actions' }, [
        this.#specs.isVisible('ctrl.today.openPast') && el('button', {
          type: 'button',
          dataset: { specId: 'ctrl.today.openPast' },
          text: pastLabel,
          onClick: () => this.#safeRun(() => this.openPastDrawer()),
        }),
        this.#specs.isVisible('ctrl.today.retire') && el('button', {
          type: 'button',
          dataset: { specId: 'ctrl.today.retire' },
          text: retireLabel,
          onClick: () => this.#safeRun(async () => {
            this.#flow.recordStep('callApi("POST", "/prototype/api/today/retire")', { elementId: 'ctrl.today.retire' });
            await this.#api.retireToday();
            await this.refresh();
            this.#notify('Today retired — fresh day started');
          }),
        }),
      ]),
    ]);

    const extra = renderDynamicChildren(this.#specs, 'region.today.header', KNOWN_TODAY_HEADER, (child, beh) => {
      this.#safeRun(() => this.#flow.executeBehavior(beh, { elementId: child.id }));
    });
    if (extra) header.appendChild(extra);
    return header;
  }

  #renderOutline(bucket) {
    const allowBlanks = this.#specs.property('region.today.outline', 'allowBlankRows', true) !== false;
    const region = el('div', { dataset: { specId: 'region.today.outline' } });

    const quickInput = el('input', {
      type: 'text',
      placeholder: this.#specs.property('ctrl.today.addTask', 'placeholder', 'Add a task to Today...'),
      dataset: { specId: 'ctrl.today.addTask' },
    });
    const quickForm = el('form', {
      className: 'quick-add-bar',
      onSubmit: (ev) => {
        ev.preventDefault();
        const title = quickInput.value;
        this.#safeRun(async () => {
          this.#flow.recordStep('callApi("POST", "/prototype/api/today/tasks")', { elementId: 'ctrl.today.addTask' });
          await this.#api.addTodayTask({ title });
          quickInput.value = '';
          await this.refresh();
          this.#notify(title.trim() ? 'Task added' : 'Blank spacer line added');
        });
      },
    }, [
      quickInput,
      el('button', { type: 'submit', className: 'primary sm', text: '+ Add task' }),
      allowBlanks && this.#specs.isVisible('ctrl.today.addBlankRow') && el('button', {
        type: 'button',
        className: 'sm',
        dataset: { specId: 'ctrl.today.addBlankRow' },
        text: this.#specs.find('ctrl.today.addBlankRow')?.label || '+ Blank spacer line',
        onClick: () => this.#safeRun(async () => {
          this.#flow.recordStep('callApi("POST", "/prototype/api/today/tasks", {"title":""})', { elementId: 'ctrl.today.addBlankRow' });
          await this.#api.addTodayTask({ title: '' });
          await this.refresh();
        }),
      }),
    ]);
    region.appendChild(quickForm);

    const activeTasks = (bucket.tasks || []).filter((t) => !t.archived);
    const byParent = new Map();
    const roots = [];
    for (const task of activeTasks) {
      if (task.parentId) {
        if (!byParent.has(task.parentId)) byParent.set(task.parentId, []);
        byParent.get(task.parentId).push(task);
      } else {
        roots.push(task);
      }
    }

    const list = el('div', { className: 'outline-list' });
    if (roots.length === 0) {
      list.appendChild(el('div', { className: 'panel muted', text: 'Your Today outline is clear. Add a task or roll items over from Past Lists.' }));
    } else {
      for (const task of roots) {
        this.#appendTaskAndChildren(list, task, byParent, false);
      }
    }
    region.appendChild(list);

    const extra = renderDynamicChildren(this.#specs, 'region.today.outline', KNOWN_TODAY_OUTLINE, (child, beh) => {
      this.#safeRun(() => this.#flow.executeBehavior(beh, { elementId: child.id }));
    });
    if (extra) region.appendChild(extra);
    return region;
  }

  #appendTaskAndChildren(list, task, byParent, isSubtask) {
    if (task.isBlank || task.title === '') {
      list.appendChild(this.#renderBlankSpacer(task, isSubtask));
    } else {
      list.appendChild(this.#renderTaskCard(task, isSubtask));
    }
    const children = byParent.get(task.id) || [];
    for (const child of children) {
      this.#appendTaskAndChildren(list, child, byParent, true);
    }
  }

  #renderBlankSpacer(task, isSubtask) {
    const input = el('input', {
      type: 'text',
      value: '',
      placeholder: 'Blank spacer — click to type (Esc keeps spacer)',
      onKeydown: (ev) => {
        if (ev.key === 'Escape') {
          ev.preventDefault();
          input.value = '';
          input.blur();
        } else if (ev.key === 'Enter' && input.value.trim() !== '') {
          ev.preventDefault();
          this.#safeRun(async () => {
            await this.#api.updateTask(task.id, { title: input.value.trim() });
            await this.refresh();
          });
        }
      },
      onBlur: () => {
        if (input.value.trim() !== '') {
          this.#safeRun(async () => {
            await this.#api.updateTask(task.id, { title: input.value.trim() });
            await this.refresh();
          });
        }
      },
    });
    return el('div', {
      className: `blank-spacer${isSubtask ? ' subtask' : ''}`,
      dataset: { specId: 'comp.today.taskRow', taskId: task.id },
    }, [
      el('span', { className: 'dim mono', text: '·' }),
      input,
      el('div', { className: 'row-actions' }, [
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Archive',
          onClick: () => this.#safeRun(async () => {
            await this.#api.archiveTask(task.id);
            await this.refresh();
          }),
        }),
      ]),
    ]);
  }

  #renderTaskCard(task, isSubtask) {
    const isDone = task.workStatus === 'done';
    const titleInput = el('input', {
      type: 'text',
      className: 'inline-title',
      value: task.title,
      onKeydown: (ev) => {
        if (ev.key === 'Enter') titleInput.blur();
        if (ev.key === 'Escape') {
          titleInput.value = task.title;
          titleInput.blur();
        }
      },
      onBlur: () => {
        if (titleInput.value !== task.title) {
          this.#safeRun(async () => {
            await this.#api.updateTask(task.id, { title: titleInput.value });
            await this.refresh();
          });
        }
      },
    });

    const meta = el('div', { className: 'row-meta' }, [
      task.priority && el('span', { className: `pill ${task.priority === 'high' ? 'red' : 'amber'}`, text: task.priority }),
      task.queueName && el('span', { className: 'pill cyan', text: `#${task.queueName}` }),
      ...(task.tags || []).map((tag) => el('span', { className: 'pill', text: tag })),
      task.rolledFrom && el('button', {
        type: 'button',
        className: 'pill purple clickable',
        dataset: { specId: 'comp.today.rolledPill' },
        text: `rolled from ${task.rolledFrom.date || task.rolledFrom.bucketId}`,
        onClick: () => {
          this.#flow.recordStep('openProvenancePeek()', { elementId: 'comp.today.rolledPill' });
          this.#peekOrigin = task.rolledFrom;
          this.render();
        },
      }),
    ]);

    const card = el('div', {
      className: `task-card${isDone ? ' done' : ''}${isSubtask ? ' subtask' : ''}`,
      dataset: { specId: 'comp.today.taskRow', taskId: task.id },
    }, [
      el('div', { className: 'task-row-main' }, [
        el('button', {
          type: 'button',
          className: `check-btn${isDone ? ' done' : ''}`,
          text: isDone ? '✓' : '',
          title: 'Toggle task status',
          onClick: () => this.#safeRun(async () => {
            const nextStatus = isDone ? 'open' : 'done';
            await this.#api.updateTask(task.id, { workStatus: nextStatus });
            await this.refresh();
          }),
        }),
        titleInput,
        meta,
        el('div', { className: 'row-actions' }, [
          !isSubtask && el('button', {
            type: 'button',
            className: 'ghost sm',
            text: '+ Sub',
            onClick: () => {
              this.#subtaskParentId = this.#subtaskParentId === task.id ? null : task.id;
              this.render();
            },
          }),
          el('button', {
            type: 'button',
            className: 'ghost sm',
            dataset: { specId: 'ctrl.steps.add' },
            text: '+ Step',
            onClick: () => {
              this.#openStepFormTaskId = this.#openStepFormTaskId === task.id ? null : task.id;
              this.render();
            },
          }),
          el('button', {
            type: 'button',
            className: 'ghost sm',
            text: 'Archive',
            onClick: () => this.#safeRun(async () => {
              await this.#api.archiveTask(task.id);
              await this.refresh();
              this.#notify('Task archived');
            }),
          }),
        ]),
      ]),
    ]);

    if (this.#subtaskParentId === task.id) {
      const subInput = el('input', { type: 'text', placeholder: 'Add subtask title...' });
      card.appendChild(el('form', {
        className: 'add-step-form',
        onSubmit: (ev) => {
          ev.preventDefault();
          this.#safeRun(async () => {
            await this.#api.addTodayTask({ title: subInput.value, parentId: task.id });
            this.#subtaskParentId = null;
            await this.refresh();
          });
        },
      }, [
        subInput,
        el('button', { type: 'submit', className: 'primary sm', text: 'Add subtask' }),
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Cancel',
          onClick: () => { this.#subtaskParentId = null; this.render(); },
        }),
      ]));
    }

    const activeSteps = (task.steps || []).filter((s) => !s.archived);
    if (activeSteps.length > 0 || this.#openStepFormTaskId === task.id) {
      card.appendChild(this.#renderStepsBlock(task, activeSteps));
    }
    return card;
  }

  #renderStepsBlock(task, steps) {
    const block = el('div', { className: 'steps-block' });
    for (const step of steps) {
      const assigneeInput = el('input', {
        type: 'text',
        className: 'step-assignee-input',
        value: step.assignee || '',
        placeholder: '@assignee',
        title: 'Assignee for this step',
        onBlur: () => {
          if (assigneeInput.value !== (step.assignee || '')) {
            this.#safeRun(async () => {
              await this.#api.updateStep(step.id, { assignee: assigneeInput.value.trim() });
              await this.refresh();
            });
          }
        },
        onKeydown: (ev) => {
          if (ev.key === 'Enter') assigneeInput.blur();
        },
      });

      const statusTone = step.stepStatus === 'done'
        ? 'green'
        : step.stepStatus === 'in_progress'
          ? 'amber'
          : '';

      block.appendChild(el('div', { className: 'step-row', dataset: { specId: 'comp.today.stepRow', stepId: step.id } }, [
        el('button', {
          type: 'button',
          className: `pill clickable ${statusTone}`,
          text: step.stepStatus || 'pending',
          title: 'Cycle step status',
          onClick: () => this.#safeRun(async () => {
            const cycle = ['pending', 'in_progress', 'done'];
            const next = cycle[(cycle.indexOf(step.stepStatus) + 1) % cycle.length];
            await this.#api.updateStep(step.id, { stepStatus: next });
            await this.refresh();
          }),
        }),
        el('span', { className: step.stepStatus === 'done' ? 'muted' : '', text: step.title }),
        assigneeInput,
        el('button', {
          type: 'button',
          className: `pill clickable ${step.aiCapable ? 'purple' : ''}`,
          dataset: { specId: 'ctrl.steps.toggleAI' },
          text: step.aiCapable ? 'AI ✓' : 'Human',
          title: 'Toggle AI capability',
          onClick: () => this.#safeRun(async () => {
            this.#flow.recordStep('callApi("POST", "/prototype/api/steps/{id}/toggle-ai")', { elementId: 'ctrl.steps.toggleAI' });
            await this.#api.toggleStepAI(step.id);
            await this.refresh();
          }),
        }),
        el('div', { className: 'row-actions' }, [
          el('button', {
            type: 'button',
            className: 'ghost sm',
            text: '×',
            title: 'Archive step',
            onClick: () => this.#safeRun(async () => {
              await this.#api.archiveStep(step.id);
              await this.refresh();
            }),
          }),
        ]),
      ]));
    }

    if (this.#openStepFormTaskId === task.id) {
      const titleField = el('input', { type: 'text', placeholder: 'Step description...' });
      const assigneeField = el('input', { type: 'text', placeholder: 'Assignee (e.g. fable, ken)', value: '' });
      const aiCheck = el('input', { type: 'checkbox', checked: true });
      block.appendChild(el('form', {
        className: 'add-step-form',
        onSubmit: (ev) => {
          ev.preventDefault();
          if (!titleField.value.trim()) return;
          this.#safeRun(async () => {
            await this.#api.addStep(task.id, {
              title: titleField.value.trim(),
              assignee: assigneeField.value.trim(),
              aiCapable: aiCheck.checked,
              stepStatus: 'pending',
            });
            this.#openStepFormTaskId = null;
            await this.refresh();
          });
        },
      }, [
        titleField,
        assigneeField,
        el('label', { className: 'pill' }, [aiCheck, 'AI']),
        el('button', { type: 'submit', className: 'primary sm', text: 'Add' }),
      ]));
    }
    return block;
  }

  #renderPastDrawer() {
    const panel = el('div', {
      className: 'drawer-panel',
      dataset: { specId: 'region.today.pastDrawer' },
      onClick: (ev) => ev.stopPropagation(),
    }, [
      el('div', { className: 'surface-header' }, [
        el('h2', { className: 'surface-title', text: 'Past Lists & Rollover' }),
        el('button', {
          type: 'button',
          className: 'ghost sm',
          text: 'Close',
          onClick: () => { this.#pastDrawerOpen = false; this.render(); },
        }),
      ]),
    ]);

    if (this.#pastBuckets.length === 0) {
      panel.appendChild(el('div', { className: 'panel muted', text: 'No retired past days yet. Retire Today to archive a day.' }));
    } else {
      for (const bucket of this.#pastBuckets) {
        const openTasks = (bucket.tasks || []).filter((t) => !t.archived && !t.isBlank && t.workStatus !== 'done' && !t.parentId);
        const card = el('div', { className: 'panel' }, [
          el('div', { className: 'surface-header' }, [
            el('div', { className: 'surface-title-group' }, [
              el('strong', { text: bucket.date || bucket.title }),
              el('span', { className: 'pill amber', text: `${bucket.openCount} open` }),
              el('span', { className: 'pill green', text: `${bucket.doneCount} done` }),
            ]),
            openTasks.length > 0 && el('button', {
              type: 'button',
              className: 'primary sm',
              dataset: { specId: 'ctrl.today.rollover' },
              text: 'Roll over all open',
              onClick: () => this.#safeRun(async () => {
                await this.#api.rolloverToday({ bucketId: bucket.id, includeOpenSubtasks: true });
                await this.refresh();
                this.#notify(`Rolled open tasks from ${bucket.date} to Today`);
              }),
            }),
          ]),
        ]);

        const itemsList = el('div', { className: 'outline-list' });
        for (const t of (bucket.tasks || []).filter((x) => !x.archived && !x.isBlank && !x.parentId)) {
          itemsList.appendChild(el('div', { className: 'step-row' }, [
            el('span', { className: `pill ${t.workStatus === 'done' ? 'green' : 'amber'}`, text: t.workStatus }),
            el('span', { text: t.title, className: 'inline-title' }),
            t.workStatus !== 'done' && el('button', {
              type: 'button',
              className: 'sm',
              dataset: { specId: 'ctrl.today.rollover' },
              text: 'Roll over to Today',
              onClick: () => this.#safeRun(async () => {
                await this.#api.rolloverToday({ sourceId: t.id, includeOpenSubtasks: true });
                await this.refresh();
                this.#notify(`Rolled "${t.title}" to Today`);
              }),
            }),
          ]));
        }
        card.appendChild(itemsList);
        panel.appendChild(card);
      }
    }

    return el('div', {
      className: 'drawer-backdrop',
      onClick: () => { this.#pastDrawerOpen = false; this.render(); },
    }, [panel]);
  }

  #renderProvenanceModal(origin) {
    return el('div', {
      className: 'modal-backdrop',
      onClick: () => { this.#peekOrigin = null; this.render(); },
    }, [
      el('div', { className: 'modal-card', onClick: (ev) => ev.stopPropagation() }, [
        el('div', { className: 'surface-header' }, [
          el('h3', { text: 'Rollover Provenance' }),
          el('button', {
            type: 'button',
            className: 'ghost sm',
            text: 'Close',
            onClick: () => { this.#peekOrigin = null; this.render(); },
          }),
        ]),
        el('div', { className: 'panel' }, [
          el('div', { text: `Origin Day: ${origin.date || 'unknown'}` }),
          el('div', { className: 'mono muted', text: `Origin Bucket: ${origin.bucketId || '-'}` }),
          el('div', { className: 'mono muted', text: `Origin Task ID: ${origin.taskId || '-'}` }),
          origin.title && el('div', { text: `Original Title: ${origin.title}` }),
        ]),
      ]),
    ]);
  }

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'Operation failed', 'error');
    }
  }
}

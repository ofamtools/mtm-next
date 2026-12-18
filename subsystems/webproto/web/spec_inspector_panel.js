import { el } from './dom_helpers.js';

const NEXT_LAYER = { L0: 'L1', L1: 'L2', L2: 'L3', L3: 'L4', L4: 'L4' };

export const PROP_TYPES = ['string', 'bool', 'int', 'enum', 'ref', 'string[]', 'list', 'object'];
export const ACTION_TRIGGERS = ['click', 'enter', 'toggle', 'submit', 'change', 'open', 'select', 'activate'];
export const COMPONENT_KINDS = ['component', 'control', 'region', 'badge', 'bar', 'drawer'];

export function inferPropType(value, explicitType) {
  if (explicitType && String(explicitType).trim()) {
    return String(explicitType).trim();
  }
  if (value === null || value === undefined) return 'any';
  if (typeof value === 'boolean') return 'bool';
  if (typeof value === 'number') return Number.isInteger(value) ? 'int' : 'number';
  if (typeof value === 'string') return 'string';
  if (Array.isArray(value)) {
    if (value.length > 0 && value.every((item) => typeof item === 'string')) {
      return 'string[]';
    }
    return 'list';
  }
  if (typeof value === 'object') return 'object';
  return 'any';
}

export function defaultValueForType(type) {
  switch (type) {
    case 'bool':
      return false;
    case 'int':
      return 0;
    case 'string[]':
    case 'list':
      return [];
    case 'object':
      return {};
    default:
      return '';
  }
}

export function formatActionName(behavior) {
  if (!behavior) return 'Action';
  if (behavior.label && String(behavior.label).trim()) {
    return String(behavior.label).trim();
  }
  if (behavior.id && String(behavior.id).trim()) {
    const parts = String(behavior.id).trim().split('.');
    const tail = parts.length > 1 ? parts.slice(1) : parts;
    const words = tail.flatMap((part) => splitWords(part));
    if (words.length > 0) return words.join(' ');
  }
  if (behavior.trigger && String(behavior.trigger).trim()) {
    return splitWords(String(behavior.trigger)).join(' ');
  }
  return 'Action';
}

function splitWords(raw) {
  const spaced = String(raw || '')
    .replace(/[_-]+/g, ' ')
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2')
    .trim();
  if (!spaced) return [];
  return spaced.split(/\s+/).map((w) => {
    const upper = w.toUpperCase();
    if (['AI', 'UI', 'ID', 'URL', 'API'].includes(upper)) return upper;
    return w.charAt(0).toUpperCase() + w.slice(1).toLowerCase();
  });
}

function slugToken(text) {
  const cleaned = String(text || '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, ' ')
    .trim();
  if (!cleaned) return 'item';
  return cleaned
    .split(/\s+/)
    .map((part, idx) => (idx === 0 ? part : part.charAt(0).toUpperCase() + part.slice(1)))
    .join('');
}

export function makeUniqueElementId(parentId, kind, label, existingElements) {
  const prefixMap = {
    control: 'ctrl',
    region: 'region',
    bar: 'region',
    header: 'region',
    drawer: 'region',
    surface: 'surface',
    badge: 'comp',
    component: 'comp',
  };
  const prefix = prefixMap[kind] || 'comp';
  const parentParts = String(parentId || 'custom').split('.');
  const scope = parentParts[1] || parentParts[0] || 'custom';
  const base = `${prefix}.${scope}.${slugToken(label)}`;
  const used = new Set((existingElements || []).map((item) => item.id));
  if (!used.has(base)) return base;
  let counter = 2;
  while (used.has(`${base}${counter}`)) counter += 1;
  return `${base}${counter}`;
}

export function layerToneClass(layer) {
  switch (layer) {
    case 'L0': return 'purple';
    case 'L1': return 'accent';
    case 'L2': return 'cyan';
    case 'L3': return 'green';
    case 'L4': return 'amber';
    default: return '';
  }
}

export class SpecInspectorPanel {
  #specs;
  #notify;
  #onSelect;
  #editingPropKey;
  #editingActionIdx;
  #addingChild;
  #lastSpecId;

  constructor(specRegistry, notify, onSelect) {
    this.#specs = specRegistry;
    this.#notify = notify;
    this.#onSelect = onSelect;
    this.#editingPropKey = null;
    this.#editingActionIdx = null;
    this.#addingChild = false;
    this.#lastSpecId = null;
  }

  resetTransientState() {
    this.#editingPropKey = null;
    this.#editingActionIdx = null;
    this.#addingChild = false;
  }

  render(specId, onLocalRerender) {
    if (this.#lastSpecId !== specId) {
      this.#lastSpecId = specId;
      this.resetTransientState();
    }
    const spec = this.#specs.find(specId) || this.#specs.find('shell.workspace');
    if (!spec) {
      return el('div', { className: 'inspector-empty muted', text: 'Click any component on the screen to inspect its properties and actions.' });
    }

    const rerender = () => {
      if (typeof onLocalRerender === 'function') onLocalRerender();
    };

    const labelInput = el('input', {
      type: 'text',
      className: 'inspector-title-input',
      value: spec.label || '',
      placeholder: 'Component name',
      ariaLabel: 'Component name',
    });
    const descInput = el('input', {
      type: 'text',
      className: 'inspector-desc-input',
      value: spec.description || '',
      placeholder: 'Short description...',
      ariaLabel: 'Component description',
    });

    const saveMeta = () => {
      const nextLabel = labelInput.value.trim() || spec.label;
      const nextDesc = descInput.value.trim();
      this.#safeRun(async () => {
        await this.#specs.updateElement(spec.id, {
          label: nextLabel,
          description: nextDesc,
        });
        this.#notify(`Saved ${nextLabel}`);
      });
    };

    const panel = el('div', { className: 'inspector-body', dataset: { specId: 'region.inspector.editor' } }, [
      this.#renderBreadcrumb(spec),
      el('div', { className: 'inspector-identity' }, [
        el('div', { className: 'inspector-badges' }, [
          el('span', { className: `pill ${layerToneClass(spec.layer)}`, text: spec.layer }),
          el('span', { className: 'pill', text: spec.kind }),
          el('span', { className: 'mono dim inspector-id-tag', text: spec.id }),
        ]),
        el('form', {
          className: 'inspector-meta-form',
          onSubmit: (ev) => {
            ev.preventDefault();
            saveMeta();
          },
        }, [
          labelInput,
          descInput,
        ]),
      ]),
      this.#renderPropertiesSection(spec, rerender),
      this.#renderActionsSection(spec, rerender),
      this.#addingChild ? this.#renderAddChildForm(spec, rerender) : null,
      el('div', { className: 'inspector-footer-actions' }, [
        el('button', {
          type: 'button',
          className: 'primary sm',
          dataset: { specId: 'ctrl.inspector.saveSpec' },
          text: 'Save Changes',
          onClick: () => saveMeta(),
        }),
        el('button', {
          type: 'button',
          className: 'sm',
          text: this.#addingChild ? 'Cancel Add' : '+ Add Component',
          onClick: () => {
            this.#addingChild = !this.#addingChild;
            rerender();
          },
        }),
        spec.layer !== 'L0' && el('button', {
          type: 'button',
          className: 'danger sm',
          text: 'Remove',
          onClick: () => this.#safeRun(async () => {
            const parentId = spec.parentId || 'shell.workspace';
            await this.#specs.removeElement(spec.id);
            this.resetTransientState();
            if (this.#onSelect) this.#onSelect(parentId);
            this.#notify(`Removed ${spec.label}`);
          }),
        }),
      ]),
    ]);

    return panel;
  }

  #renderBreadcrumb(spec) {
    const chain = this.#specs.ancestorsOf(spec.id);
    const items = [];
    chain.forEach((node, idx) => {
      if (idx > 0) items.push(el('span', { className: 'dim crumb-sep', text: '›' }));
      items.push(el('button', {
        type: 'button',
        className: `crumb-btn${node.id === spec.id ? ' active' : ''}`,
        text: node.label,
        title: `${node.layer} · ${node.id}`,
        onClick: () => {
          if (this.#onSelect) this.#onSelect(node.id);
        },
      }));
    });
    return el('div', { className: 'inspector-breadcrumb', ariaLabel: 'Component hierarchy' }, items);
  }

  #renderPropertiesSection(spec, rerender) {
    const props = { ...(spec.properties || {}) };
    const propTypes = { ...(spec.propTypes || {}) };
    const keys = Array.from(new Set([...Object.keys(props), ...Object.keys(propTypes)])).sort();

    const rows = keys.map((key) => {
      const resolvedType = inferPropType(props[key], propTypes[key]);
      if (this.#editingPropKey === key) {
        return this.#renderPropEditRow(spec, key, resolvedType, props, propTypes, rerender);
      }
      return el('div', {
        className: 'prop-row',
        title: 'Click to edit property name or type',
        onClick: () => {
          this.#editingPropKey = key;
          this.#editingActionIdx = null;
          rerender();
        },
      }, [
        el('span', { className: 'prop-name mono', text: key }),
        el('span', { className: 'prop-type-pill', text: resolvedType }),
        el('button', {
          type: 'button',
          className: 'ghost sm row-remove-btn',
          text: '×',
          title: `Remove ${key}`,
          onClick: (ev) => {
            ev.stopPropagation();
            const nextProps = { ...props };
            const nextTypes = { ...propTypes };
            delete nextProps[key];
            delete nextTypes[key];
            this.#safeRun(async () => {
              await this.#specs.updateElement(spec.id, {
                properties: nextProps,
                propTypes: nextTypes,
              });
              this.#notify(`Removed property ${key}`);
            });
          },
        }),
      ]);
    });

    const newNameInput = el('input', {
      type: 'text',
      className: 'compact-input',
      placeholder: 'propName',
      ariaLabel: 'New property name',
    });
    const newTypeSelect = el('select', {
      className: 'compact-select',
      ariaLabel: 'New property type',
    }, PROP_TYPES.map((t) => el('option', { value: t, text: t })));

    const addForm = el('form', {
      className: 'inline-add-row',
      onSubmit: (ev) => {
        ev.preventDefault();
        const name = newNameInput.value.trim();
        if (!name) return;
        const type = newTypeSelect.value || 'string';
        const nextProps = { ...props };
        if (!(name in nextProps)) {
          nextProps[name] = defaultValueForType(type);
        }
        const nextTypes = { ...propTypes, [name]: type };
        this.#safeRun(async () => {
          await this.#specs.updateElement(spec.id, {
            properties: nextProps,
            propTypes: nextTypes,
          });
          this.#notify(`Added property ${name}: ${type}`);
        });
      },
    }, [
      newNameInput,
      newTypeSelect,
      el('button', { type: 'submit', className: 'sm', text: '+ Add' }),
    ]);

    return el('section', { className: 'inspector-section' }, [
      el('div', { className: 'inspector-section-head' }, [
        el('span', { className: 'inspector-section-title', text: 'Properties' }),
        el('span', { className: 'dim count-badge', text: String(keys.length) }),
      ]),
      el('div', { className: 'prop-table' }, [
        el('div', { className: 'prop-table-head' }, [
          el('span', { text: 'Name' }),
          el('span', { text: 'Type' }),
          el('span', { text: '' }),
        ]),
        rows.length > 0
          ? el('div', { className: 'prop-table-body' }, rows)
          : el('div', { className: 'inspector-none muted', text: 'No properties yet' }),
      ]),
      addForm,
    ]);
  }

  #renderPropEditRow(spec, originalKey, currentType, props, propTypes, rerender) {
    const nameInput = el('input', {
      type: 'text',
      className: 'compact-input mono',
      value: originalKey,
      ariaLabel: 'Property name',
    });
    const typeOptions = PROP_TYPES.includes(currentType) ? PROP_TYPES : [currentType, ...PROP_TYPES];
    const typeSelect = el('select', {
      className: 'compact-select',
      ariaLabel: 'Property type',
    }, typeOptions.map((t) => el('option', { value: t, text: t, selected: t === currentType })));

    return el('form', {
      className: 'prop-edit-row',
      onClick: (ev) => ev.stopPropagation(),
      onSubmit: (ev) => {
        ev.preventDefault();
        const nextKey = nameInput.value.trim();
        if (!nextKey) return;
        const nextType = typeSelect.value;
        const nextProps = { ...props };
        const nextTypes = { ...propTypes };
        const existingVal = nextProps[originalKey];
        if (nextKey !== originalKey) {
          delete nextProps[originalKey];
          delete nextTypes[originalKey];
        }
        nextProps[nextKey] = existingVal !== undefined ? existingVal : defaultValueForType(nextType);
        nextTypes[nextKey] = nextType;
        this.#editingPropKey = null;
        this.#safeRun(async () => {
          await this.#specs.updateElement(spec.id, {
            properties: nextProps,
            propTypes: nextTypes,
          });
          this.#notify(`Updated property ${nextKey}: ${nextType}`);
        });
      },
    }, [
      nameInput,
      typeSelect,
      el('button', { type: 'submit', className: 'primary sm', text: '✓', title: 'Save property' }),
      el('button', {
        type: 'button',
        className: 'ghost sm',
        text: '✕',
        title: 'Cancel',
        onClick: () => {
          this.#editingPropKey = null;
          rerender();
        },
      }),
    ]);
  }

  #renderActionsSection(spec, rerender) {
    const behaviors = structuredClone(spec.behaviors || []);

    const rows = behaviors.map((beh, idx) => {
      const displayName = formatActionName(beh);
      const trigger = beh.trigger || 'click';
      if (this.#editingActionIdx === idx) {
        return this.#renderActionEditRow(spec, behaviors, idx, displayName, trigger, rerender);
      }
      return el('div', {
        className: 'action-row',
        title: 'Click to edit action name or trigger',
        onClick: () => {
          this.#editingActionIdx = idx;
          this.#editingPropKey = null;
          rerender();
        },
      }, [
        el('span', { className: 'action-name', text: displayName }),
        el('span', { className: 'trigger-pill', text: trigger }),
        el('button', {
          type: 'button',
          className: 'ghost sm row-remove-btn',
          text: '×',
          title: `Remove ${displayName}`,
          onClick: (ev) => {
            ev.stopPropagation();
            const next = behaviors.filter((_, i) => i !== idx);
            this.#safeRun(async () => {
              await this.#specs.updateElement(spec.id, { behaviors: next });
              this.#notify(`Removed action ${displayName}`);
            });
          },
        }),
      ]);
    });

    const newActionInput = el('input', {
      type: 'text',
      className: 'compact-input',
      placeholder: 'Action name (e.g. Duplicate Task)',
      ariaLabel: 'New action name',
    });
    const newTriggerSelect = el('select', {
      className: 'compact-select',
      ariaLabel: 'Action trigger',
    }, ACTION_TRIGGERS.map((t) => el('option', { value: t, text: t })));

    const addForm = el('form', {
      className: 'inline-add-row',
      onSubmit: (ev) => {
        ev.preventDefault();
        const label = newActionInput.value.trim();
        if (!label) return;
        const trigger = newTriggerSelect.value || 'click';
        const next = [
          ...behaviors,
          {
            id: `${spec.id}.${slugToken(label)}`,
            label,
            trigger,
            controlFlow: [],
          },
        ];
        this.#safeRun(async () => {
          await this.#specs.updateElement(spec.id, { behaviors: next });
          this.#notify(`Added action ${label}`);
        });
      },
    }, [
      newActionInput,
      newTriggerSelect,
      el('button', { type: 'submit', className: 'sm', text: '+ Add' }),
    ]);

    return el('section', { className: 'inspector-section' }, [
      el('div', { className: 'inspector-section-head' }, [
        el('span', { className: 'inspector-section-title', text: 'Actions' }),
        el('span', { className: 'dim count-badge', text: String(behaviors.length) }),
      ]),
      el('div', { className: 'action-list' }, rows.length > 0
        ? rows
        : [el('div', { className: 'inspector-none muted', text: 'No actions yet' })]),
      addForm,
    ]);
  }

  #renderActionEditRow(spec, behaviors, idx, currentName, currentTrigger, rerender) {
    const nameInput = el('input', {
      type: 'text',
      className: 'compact-input',
      value: currentName,
      ariaLabel: 'Action name',
    });
    const triggerOptions = ACTION_TRIGGERS.includes(currentTrigger)
      ? ACTION_TRIGGERS
      : [currentTrigger, ...ACTION_TRIGGERS];
    const triggerSelect = el('select', {
      className: 'compact-select',
      ariaLabel: 'Action trigger',
    }, triggerOptions.map((t) => el('option', { value: t, text: t, selected: t === currentTrigger })));

    return el('form', {
      className: 'prop-edit-row',
      onClick: (ev) => ev.stopPropagation(),
      onSubmit: (ev) => {
        ev.preventDefault();
        const nextLabel = nameInput.value.trim();
        if (!nextLabel) return;
        const next = structuredClone(behaviors);
        next[idx] = {
          ...next[idx],
          label: nextLabel,
          trigger: triggerSelect.value || 'click',
        };
        this.#editingActionIdx = null;
        this.#safeRun(async () => {
          await this.#specs.updateElement(spec.id, { behaviors: next });
          this.#notify(`Updated action ${nextLabel}`);
        });
      },
    }, [
      nameInput,
      triggerSelect,
      el('button', { type: 'submit', className: 'primary sm', text: '✓', title: 'Save action' }),
      el('button', {
        type: 'button',
        className: 'ghost sm',
        text: '✕',
        title: 'Cancel',
        onClick: () => {
          this.#editingActionIdx = null;
          rerender();
        },
      }),
    ]);
  }

  #renderAddChildForm(parentSpec, rerender) {
    const suggestedLayer = NEXT_LAYER[parentSpec.layer] || 'L4';
    const defaultKind = suggestedLayer === 'L4' ? 'control' : suggestedLayer === 'L2' ? 'region' : 'component';
    const nameInput = el('input', {
      type: 'text',
      className: 'compact-input',
      placeholder: 'Component name (e.g. Priority Filter)',
      ariaLabel: 'Child component name',
    });
    const kindSelect = el('select', {
      className: 'compact-select',
      ariaLabel: 'Child component kind',
    }, COMPONENT_KINDS.map((k) => el('option', { value: k, text: k, selected: k === defaultKind })));

    return el('form', {
      className: 'add-child-card',
      onSubmit: (ev) => {
        ev.preventDefault();
        const label = nameInput.value.trim();
        if (!label) return;
        const kind = kindSelect.value || defaultKind;
        const newId = makeUniqueElementId(parentSpec.id, kind, label, this.#specs.listAll());
        this.#safeRun(async () => {
          await this.#specs.addElement(parentSpec.id, {
            id: newId,
            parentId: parentSpec.id,
            layer: suggestedLayer,
            kind,
            label,
            properties: { visible: true, order: 99 },
            propTypes: { visible: 'bool', order: 'int' },
            behaviors: kind === 'control'
              ? [{ id: `${newId}.click`, label, trigger: 'click', controlFlow: [] }]
              : [],
          });
          this.#addingChild = false;
          if (this.#onSelect) this.#onSelect(newId);
          this.#notify(`Added ${label} inside ${parentSpec.label}`);
        });
      },
    }, [
      el('div', { className: 'inspector-section-head' }, [
        el('span', { className: 'inspector-section-title', text: `Add inside ${parentSpec.label}` }),
        el('span', { className: `pill ${layerToneClass(suggestedLayer)}`, text: suggestedLayer }),
      ]),
      el('div', { className: 'inline-add-row' }, [
        nameInput,
        kindSelect,
        el('button', { type: 'submit', className: 'primary sm', text: 'Create' }),
      ]),
    ]);
  }

  async #safeRun(fn) {
    try {
      await fn();
    } catch (err) {
      this.#notify(err.message || 'Inspector error', 'error');
    }
  }
}

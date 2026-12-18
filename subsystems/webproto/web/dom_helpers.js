export function el(tag, attrs = {}, children = []) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key === 'className') {
      node.className = String(value);
    } else if (key === 'text') {
      node.textContent = String(value);
    } else if (key === 'dataset' && typeof value === 'object') {
      for (const [dk, dv] of Object.entries(value)) {
        if (dv !== undefined && dv !== null) {
          node.dataset[dk] = String(dv);
        }
      }
    } else if (key.startsWith('on') && typeof value === 'function') {
      node.addEventListener(key.slice(2).toLowerCase(), value);
    } else if (value === true) {
      node.setAttribute(key, '');
    } else {
      node.setAttribute(key, String(value));
    }
  }
  const items = Array.isArray(children) ? children : [children];
  for (const child of items) {
    if (child === undefined || child === null || child === false) continue;
    if (typeof child === 'string' || typeof child === 'number') {
      node.appendChild(document.createTextNode(String(child)));
    } else {
      node.appendChild(child);
    }
  }
  return node;
}

export function clear(node) {
  while (node.firstChild) {
    node.removeChild(node.firstChild);
  }
}

export function formatDuration(ms) {
  const num = Number(ms || 0);
  if (num < 1000) return `${num}ms`;
  const secs = (num / 1000).toFixed(1);
  return `${secs}s`;
}

export function renderDynamicChildren(specRegistry, parentId, knownIds, onTriggerBehavior) {
  const children = specRegistry
    .childrenOf(parentId)
    .filter((child) => !knownIds.has(child.id) && child.properties?.visible !== false);
  if (children.length === 0) return null;

  return el('div', { className: 'spec-custom-slot' }, children.map((child) => {
    const primaryBehavior = (child.behaviors || [])[0];
    return el('button', {
      type: 'button',
      className: 'spec-custom-chip',
      dataset: { specId: child.id },
      title: child.description || `${child.layer} ${child.kind}`,
      onClick: () => {
        if (primaryBehavior && onTriggerBehavior) {
          onTriggerBehavior(child, primaryBehavior);
        }
      },
    }, [
      el('span', { className: 'pill purple', text: child.layer }),
      el('span', { text: child.label }),
    ]);
  }));
}

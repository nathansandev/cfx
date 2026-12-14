'use strict';

// Keep source offsets intact while skipping strings and comments.
function scan(line, state) {
  const start = state.mode;
  let eq = -1;
  let comment = line.length;
  let block = false;
  for (let i = 0; i < line.length; i++) {
    if (state.mode === 'block') {
      if (line.startsWith('*/', i)) { state.mode = ''; i++; }
    } else if (state.mode) {
      if (line[i] === '\\') i++;
      else if (line.startsWith(state.mode, i)) {
        i += state.mode.length - 1;
        state.mode = '';
      }
    } else if (line.startsWith('/*', i)) {
      block = true;
      state.mode = 'block';
      i++;
    } else if (line.startsWith('//', i) || line[i] === '#') {
      comment = i;
      break;
    } else if (line[i] === '"') {
      state.mode = line.startsWith('"""', i) ? '"""' : '"';
      i += state.mode.length - 1;
    } else if (line[i] === '=' && eq < 0) eq = i;
  }
  const inside = Boolean(state.mode) || comment < line.length;
  if (state.mode === '"') state.mode = '';
  return { eq, code: line.slice(0, comment), inside, skip: start || block || state.mode };
}

function formatText(text) {
  const state = {};
  // Replace line content only. Never reconstruct the line separators.
  return text.replace(/[^\r\n]+/g, line => {
    const { eq, code, skip } = scan(line, state);
    if (skip) return line;
    const suffix = line.slice(code.length);
    let formatted = code.trimEnd();
    if (eq >= 0 && code.slice(eq + 1).trim()) {
      formatted = code.slice(0, eq).trimEnd() + ' = ' + code.slice(eq + 1).trim();
    } else if (formatted.trimStart().startsWith('[')) {
      formatted = formatted.trimStart();
    }
    if (!suffix) return formatted;
    return formatted ? formatted + ' ' + suffix : line;
  });
}

const keyPath = /^(?:[A-Za-z_-][\w-]*|"(?:\\.|[^"\\])+")(?:\s*\.\s*(?:[A-Za-z_-][\w-]*|"(?:\\.|[^"\\])+"))*$/;

function analyze(lines, cursor) {
  const state = {};
  const fields = new Map();
  const strings = new Map();
  let section = '', array = '', used = new Set(), context;
  const scopes = new Map([['', used]]);
  function newEntry(name) {
    for (const key of scopes.keys()) {
      if (key.startsWith(name + '.')) scopes.delete(key);
    }
    scopes.set(name, new Set());
  }
  for (let i = 0; i < lines.length; i++) {
    if (i === cursor?.line) {
      const prefix = lines[i].slice(0, cursor.character);
      context = { ...scan(prefix, { ...state }), section, used };
    }
    const { code, eq, skip } = scan(lines[i], state);
    if (skip) continue;
    const line = code.trim();
    if (line === '---' && array) {
      section = array;
      newEntry(section);
      used = scopes.get(section);
      continue;
    }
    const header = /^(?:\[\[(.+)\]\]|\[(.+)\])$/.exec(line);
    if (header) {
      section = (header[1] || header[2]).trim();
      if (header[1]) array = section;
      else if (!section.startsWith(array + '.')) array = '';
      if (header[1]) newEntry(section);
      used = scopes.get(section) || new Set();
      scopes.set(section, used);
      if (!fields.has(section)) fields.set(section, new Set());
    } else if (eq >= 0) {
      const key = code.slice(0, eq).replace(/:\s*[a-z]+\s*$/i, '').trim();
      if (!keyPath.test(key)) continue;
      if (!fields.has(section)) fields.set(section, new Set());
      fields.get(section).add(key);
      if (i !== cursor?.line) used.add(key);
      const value = code.slice(eq + 1).trim();
      if (/^"(?:\\.|[^"\\])*"$/.test(value)) {
        if (!strings.has(key)) strings.set(key, new Set());
        strings.get(key).add(value);
      }
    }
  }
  return { fields, strings, context };
}

module.exports = { analyze, formatText };

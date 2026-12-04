// CodeMirror lives in its own chunk: only the file editor imports this module.
import { basicSetup } from 'codemirror'
import { EditorState, StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView, type DecorationSet } from '@codemirror/view'
import { StreamLanguage } from '@codemirror/language'
import { yaml } from '@codemirror/lang-yaml'
import { json } from '@codemirror/lang-json'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import { properties } from '@codemirror/legacy-modes/mode/properties'

export interface CodeEditor {
  setDoc(doc: string): void
  markError(line: number): void
  destroy(): void
}

const setError = StateEffect.define<number>()
const errorLine = Decoration.line({ class: 'cm-error-line' })
const errorField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    if (tr.docChanged) return Decoration.none
    for (const e of tr.effects) {
      if (e.is(setError)) {
        if (e.value < 1 || e.value > tr.state.doc.lines) return Decoration.none
        return Decoration.set([errorLine.range(tr.state.doc.line(e.value).from)])
      }
    }
    return deco
  },
  provide: (f) => EditorView.decorations.from(f),
})

function language(ext: string) {
  switch (ext) {
    case 'yml':
    case 'yaml':
      return yaml()
    case 'json':
    case 'json5':
      return json()
    case 'toml':
      return StreamLanguage.define(toml)
    case 'properties':
    case 'cfg':
    case 'conf':
      return StreamLanguage.define(properties)
  }
  return []
}

const theme = EditorView.theme({
  '&': { fontSize: '14px', backgroundColor: 'var(--surface)', color: 'var(--ink)', borderRadius: '14px' },
  '.cm-content': { fontFamily: "ui-monospace, 'SFMono-Regular', Menlo, monospace", caretColor: 'var(--action)' },
  '.cm-gutters': { backgroundColor: 'var(--ground)', color: 'var(--ink-2)', border: 'none' },
  '.cm-activeLine, .cm-activeLineGutter': { backgroundColor: 'var(--ground)' },
  '&.cm-focused': { outline: '3px solid var(--action-ring)' },
  '.cm-error-line': { backgroundColor: 'var(--bad-tint)' },
  '.cm-selectionBackground, &.cm-focused .cm-selectionBackground': { backgroundColor: 'var(--selection)' },
})

export function createEditor(
  el: HTMLElement,
  doc: string,
  ext: string,
  onChange: (doc: string) => void,
  options: { readOnly?: boolean } = {},
): CodeEditor {
  const view = new EditorView({
    parent: el,
    state: EditorState.create({
      doc,
      extensions: [
        basicSetup,
        language(ext),
        theme,
        errorField,
        EditorView.lineWrapping,
        ...(options.readOnly ? [EditorState.readOnly.of(true), EditorView.editable.of(false)] : []),
        EditorView.updateListener.of((u) => {
          if (u.docChanged) onChange(u.state.doc.toString())
        }),
      ],
    }),
  })
  return {
    setDoc(next: string) {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: next } })
    },
    markError(line: number) {
      view.dispatch({ effects: setError.of(line) })
      if (line >= 1 && line <= view.state.doc.lines) {
        view.dispatch({ effects: EditorView.scrollIntoView(view.state.doc.line(line).from, { y: 'center' }) })
      }
    },
    destroy: () => view.destroy(),
  }
}

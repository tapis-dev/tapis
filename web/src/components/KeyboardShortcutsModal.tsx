import { ModalDialog } from "./ModalDialog";
import type { UIStrings } from "../i18n";

interface KeyboardShortcutsModalProps {
  open: boolean;
  isMac: boolean;
  t: UIStrings["shortcuts"];
  onClose: () => void;
}

export function KeyboardShortcutsModal({ open, isMac, t, onClose }: KeyboardShortcutsModalProps) {
  return (
    <ModalDialog open={open} title={t.modalTitle} onClose={onClose}>
      <p>{t.modalDesc}</p>
      <ul className="shortcuts-list">
        <li><span>{t.nextPrevDoc}</span><span><kbd>J</kbd> / <kbd>K</kbd></span></li>
        <li><span>{t.toggleHighlights}</span><kbd>X</kbd></li>
        <li><span>{t.approveSync}</span><kbd>{isMac ? "⌘ + Enter" : "Ctrl + Enter"}</kbd></li>
        <li><span>{t.focusFields}</span><kbd>Tab</kbd></li>
        <li><span>{t.zoomCanvas}</span><kbd>{isMac ? "⌘ + Scroll" : "Ctrl + Scroll"}</kbd></li>
        <li><span>{t.closeDialog}</span><kbd>Esc</kbd></li>
      </ul>
      <div className="modal-actions">
        <button type="button" className="btn btn-sm btn-ink" autoFocus onClick={onClose}>
          {t.closeBtn}
        </button>
      </div>
    </ModalDialog>
  );
}

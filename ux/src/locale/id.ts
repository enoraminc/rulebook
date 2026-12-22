import type { CardStrings } from "./strings.js";

/** Indonesian. */
export const id: CardStrings = {
  verbs: { bless: "Setujui", hold: "Tunda", reject: "Tolak", answer: "Jawab" },
  severity: { info: "INFO", warning: "PERLU TINDAKAN", critical: "MENDESAK" },
  mode: {
    auto: "OTOMATIS",
    propose: "DIUSULKAN",
    silent_assent: "JALAN KECUALI DITOLAK",
    deliberate: "KEPUTUSAN BERSAMA",
  },
  holdPlaceholder: "Pertanyaan Anda…",
  rejectPlaceholder: "Alasan (wajib)",
  answerPlaceholder: "Jawaban Anda…",
  send: "Kirim",
  cancel: "Batal",
  expired: "Kedaluwarsa: kartu ini tidak bisa disetujui lagi",
  stampBlessed: "DISETUJUI",
  stampRejected: "DITOLAK",
  feedLoading: "Memuat kartu…",
  feedError: "Gagal memuat kartu",
  feedEmpty: "Tidak ada yang perlu Anda putuskan",
};

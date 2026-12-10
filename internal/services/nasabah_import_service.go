package services

import (
	"fmt"
	"log"
	"regexp"
	"time"

	"enviroo-be/internal/adapters/mailer"
	"enviroo-be/internal/models"

	"gorm.io/gorm"
)

const (
	subjekEmailAktivasiNasabah = "Aktivasi Akun Nasabah Enviroo"

	StatusBarisImportOK    = "ok"
	StatusBarisImportError = "error"

	JalurImportUserBaru = "user_baru"
	JalurImportUserLama = "user_lama"

	maksPanjangIDPengguna = 25
)

var polaEmailImport = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

type ImportNasabahInput struct {
	BankID  string
	AdminID string
	Rows    []BarisImportNasabah
}

type StatusBarisImport struct {
	Baris       int     `json:"baris"`
	Status      string  `json:"status"`
	Jalur       string  `json:"jalur"`
	UserID      string  `json:"id_pengguna"`
	Nama        string  `json:"nama"`
	Email       string  `json:"email"`
	NoWhatsapp  string  `json:"no_whatsapp"`
	NoRekening  string  `json:"no_rekening"`
	SaldoRupiah float64 `json:"saldo_rupiah"`
	SaldoPoin   float64 `json:"saldo_poin"`
	Pesan       string  `json:"pesan,omitempty"`
}

type HasilValidasiImport struct {
	Total        int                 `json:"total"`
	Valid        int                 `json:"valid"`
	Error        int                 `json:"error"`
	BisaDiimport bool                `json:"bisa_diimport"`
	Baris        []StatusBarisImport `json:"baris"`
}

type HasilImportNasabah struct {
	Total     int      `json:"total"`
	Berhasil  int      `json:"berhasil"`
	NasabahID []string `json:"nasabah_id"`
}

type emailAktivasiImport struct {
	Email     string
	Nama      string
	OTP       string
	ExpiredAt time.Time
}

func (s *nasabahService) ValidasiImportNasabah(in ImportNasabahInput) (*HasilValidasiImport, error) {
	if len(in.Rows) == 0 {
		return nil, errBadRequest("Tidak ada baris data untuk divalidasi")
	}
	if _, err := s.repo.FindBank(in.BankID); err != nil {
		return nil, errNotFound("Bank tidak ditemukan")
	}

	idPengguna := make([]string, 0, len(in.Rows))
	emails := make([]string, 0, len(in.Rows))
	for _, baris := range in.Rows {
		if baris.UserID != "" {
			idPengguna = append(idPengguna, baris.UserID)
		}
		if baris.Email != "" {
			emails = append(emails, baris.Email)
		}
	}

	userTerdaftar, err := s.repo.FindUsersByIDs(idPengguna)
	if err != nil {
		return nil, errInternal("Gagal memvalidasi data user")
	}
	userByID := make(map[string]models.User, len(userTerdaftar))
	for _, u := range userTerdaftar {
		userByID[u.UserID] = u
	}

	pemakaiEmail, err := s.repo.FindUsersByEmails(emails)
	if err != nil {
		return nil, errInternal("Gagal memvalidasi data user")
	}
	idPemakaiEmail := make(map[string]string, len(pemakaiEmail))
	for _, u := range pemakaiEmail {
		idPemakaiEmail[u.Email] = u.UserID
	}

	nasabahTerdaftar, err := s.repo.FindNasabahByUserIDs(idPengguna)
	if err != nil {
		return nil, errInternal("Gagal memvalidasi data nasabah")
	}
	nasabahByID := make(map[string][]models.Nasabah, len(nasabahTerdaftar))
	for _, n := range nasabahTerdaftar {
		nasabahByID[n.UserID] = append(nasabahByID[n.UserID], n)
	}

	hasil := &HasilValidasiImport{
		Total: len(in.Rows),
		Baris: make([]StatusBarisImport, 0, len(in.Rows)),
	}
	idDipakai := make(map[string]int, len(in.Rows))
	emailDipakai := make(map[string]int, len(in.Rows))

	for _, baris := range in.Rows {
		status := StatusBarisImport{
			Baris:       baris.Baris,
			Jalur:       JalurImportUserBaru,
			UserID:      baris.UserID,
			Nama:        baris.Nama,
			Email:       baris.Email,
			NoWhatsapp:  baris.NoWhatsapp,
			NoRekening:  baris.NoRekening,
			SaldoRupiah: baris.SaldoRupiah,
			SaldoPoin:   baris.SaldoPoin,
		}

		user, sudahJadiUser := userByID[baris.UserID]
		if sudahJadiUser {
			status.Jalur = JalurImportUserLama
			status.Nama = user.Nama
			status.Email = user.Email
			status.NoWhatsapp = user.NoWhatsapp
		}

		pesan := cekBarisImportNasabah(baris, in.BankID, sudahJadiUser,
			idPemakaiEmail, nasabahByID[baris.UserID], idDipakai, emailDipakai)
		if pesan == "" {
			status.Status = StatusBarisImportOK
			hasil.Valid++
		} else {
			status.Status = StatusBarisImportError
			status.Pesan = pesan
			hasil.Error++
		}

		if baris.UserID != "" {
			if _, ada := idDipakai[baris.UserID]; !ada {
				idDipakai[baris.UserID] = baris.Baris
			}
		}
		if baris.Email != "" && !sudahJadiUser {
			if _, ada := emailDipakai[baris.Email]; !ada {
				emailDipakai[baris.Email] = baris.Baris
			}
		}

		hasil.Baris = append(hasil.Baris, status)
	}

	hasil.BisaDiimport = hasil.Error == 0
	return hasil, nil
}

func (s *nasabahService) ImportNasabah(in ImportNasabahInput) (*HasilImportNasabah, error) {
	laporan, err := s.ValidasiImportNasabah(in)
	if err != nil {
		return nil, err
	}
	if laporan.Error > 0 {
		return nil, errUnprocessable(
			fmt.Sprintf("%d dari %d baris masih error. Tidak ada nasabah yang didaftarkan, perbaiki dulu filenya.", laporan.Error, laporan.Total),
			map[string]interface{}{"laporan": laporan},
		)
	}

	bank, err := s.repo.FindBank(in.BankID)
	if err != nil {
		return nil, errNotFound("Bank tidak ditemukan")
	}

	var nasabahIDs []string
	var antreanEmail []emailAktivasiImport

	txErr := s.db.Transaction(func(tx *gorm.DB) error {
		ids := make([]string, 0, len(laporan.Baris))
		antrean := make([]emailAktivasiImport, 0, len(laporan.Baris))

		for _, baris := range laporan.Baris {
			if baris.Jalur == JalurImportUserBaru {
				if err := s.repo.CreateUser(tx, &models.User{
					UserID:     baris.UserID,
					Nama:       baris.Nama,
					Email:      baris.Email,
					NoWhatsapp: baris.NoWhatsapp,
				}); err != nil {
					return errInternal(fmt.Sprintf("Baris %d: gagal membuat user: %s", baris.Baris, err.Error()))
				}
			}

			nasabah, otp, expiredAt, err := s.daftarkanNasabah(tx, pendaftaranNasabah{
				UserID:      baris.UserID,
				BankID:      in.BankID,
				AdminID:     in.AdminID,
				NoRekening:  baris.NoRekening,
				SaldoRupiah: baris.SaldoRupiah,
				SaldoPoin:   baris.SaldoPoin,
			})
			if err != nil {
				return err
			}

			ids = append(ids, nasabah.NasabahID)
			antrean = append(antrean, emailAktivasiImport{
				Email:     baris.Email,
				Nama:      baris.Nama,
				OTP:       otp,
				ExpiredAt: expiredAt,
			})
		}

		nasabahIDs = ids
		antreanEmail = antrean
		return nil
	})
	if txErr != nil {
		return nil, bungkusTxError(txErr, "Gagal menyimpan data import nasabah")
	}

	s.kirimEmailAktivasiBatch(bank.NamaBank, antreanEmail)

	return &HasilImportNasabah{
		Total:     laporan.Total,
		Berhasil:  len(nasabahIDs),
		NasabahID: nasabahIDs,
	}, nil
}

func cekBarisImportNasabah(baris BarisImportNasabah, bankID string, sudahJadiUser bool,
	idPemakaiEmail map[string]string, nasabahUser []models.Nasabah,
	idDipakai, emailDipakai map[string]int) string {

	if baris.ErrorFormat != "" {
		return baris.ErrorFormat
	}
	if baris.UserID == "" {
		return "ID Pengguna wajib diisi"
	}
	if len(baris.UserID) > maksPanjangIDPengguna {
		return fmt.Sprintf("ID Pengguna maksimal %d karakter", maksPanjangIDPengguna)
	}
	if barisSebelumnya, ada := idDipakai[baris.UserID]; ada {
		return fmt.Sprintf("ID Pengguna ini sudah ada di baris %d", barisSebelumnya)
	}
	if baris.SaldoRupiah < 0 || baris.SaldoPoin < 0 {
		return "Saldo awal tidak boleh negatif"
	}

	if !sudahJadiUser {
		if baris.Nama == "" {
			return "Nama wajib diisi untuk ID Pengguna yang belum terdaftar"
		}
		if baris.Email == "" {
			return "Email wajib diisi untuk ID Pengguna yang belum terdaftar"
		}
		if !polaEmailImport.MatchString(baris.Email) {
			return "Format email tidak valid"
		}
		if barisSebelumnya, ada := emailDipakai[baris.Email]; ada {
			return fmt.Sprintf("Email ini sudah ada di baris %d", barisSebelumnya)
		}
		if _, ada := idPemakaiEmail[baris.Email]; ada {
			return "Email sudah digunakan"
		}
		return ""
	}

	adaAktif := false
	pendingDiBankLain := false
	var diBankIni *models.Nasabah
	for i, n := range nasabahUser {
		if n.StatusNasabah == models.Aktif {
			adaAktif = true
		}
		if n.StatusNasabah == models.Pending && n.BankID != bankID {
			pendingDiBankLain = true
		}
		if n.BankID == bankID {
			diBankIni = &nasabahUser[i]
		}
	}

	if adaAktif {
		return "User sudah memiliki akun nasabah aktif. Nonaktifkan akun nasabah yang ada terlebih dahulu."
	}
	if pendingDiBankLain {
		return "User masih dalam proses pendaftaran di bank sampah lain. Selesaikan atau batalkan pendaftaran tersebut terlebih dahulu."
	}
	if diBankIni != nil {
		if diBankIni.StatusNasabah == models.Nonaktif {
			return "User pernah terdaftar di bank sampah ini. Gunakan fitur aktivasi untuk mengaktifkan kembali."
		}
		return "User sudah terdaftar sebagai nasabah di bank sampah ini."
	}

	return ""
}

func (s *nasabahService) kirimEmailAktivasiBatch(namaBank string, antrean []emailAktivasiImport) {
	if len(antrean) == 0 {
		return
	}

	JalankanLatar(func() {
		for _, item := range antrean {
			body := s.bodyEmailAktivasi(item.Nama, namaBank, item.OTP, item.ExpiredAt)
			if err := s.mailer.SendEmail(mailer.Params{
				To:      item.Email,
				Subject: subjekEmailAktivasiNasabah,
				Body:    body,
			}); err != nil {
				log.Printf("[Import Nasabah] Gagal kirim email aktivasi ke %s: %v", item.Email, err)
			}
		}
	})
}

package services

import (
	"errors"
	"time"

	"enviroo-be/internal/idgen"
	"enviroo-be/internal/models"

	"gorm.io/gorm"
)

const (
	jamMulaiSetoranAwal   = "00:00:00"
	jamSelesaiSetoranAwal = "23:59:59"
)

type SesiSetoranAwalResult struct {
	PenimbanganID string    `json:"penimbangan_id"`
	JadwalID      string    `json:"jadwal_id"`
	TanggalSesi   time.Time `json:"tanggal_sesi"`
	BaruDibuat    bool      `json:"baru_dibuat"`
}

type InputSetoranAwalInput struct {
	BankID    string
	NasabahID string
	AdminID   string
	Items     []ItemSetoranReq
}

func tanggalSesiSetoranAwal() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

func (s *setoranService) SiapkanSesiSetoranAwal(bankID, adminID string) (*SesiSetoranAwalResult, error) {
	admin, err := s.repo.FindAdminAktif(adminID)
	if err != nil {
		return nil, errForbidden("Admin tidak aktif atau tidak ditemukan")
	}
	if _, err := s.repo.FindBankSampah(bankID); err != nil {
		return nil, errNotFound("Bank sampah tidak ditemukan")
	}

	tanggal := tanggalSesiSetoranAwal()

	hasil, txErr := s.rakitSesiSetoranAwal(bankID, adminID, admin.UserID, tanggal)
	if errors.Is(txErr, gorm.ErrDuplicatedKey) {
		hasil, txErr = s.rakitSesiSetoranAwal(bankID, adminID, admin.UserID, tanggal)
	}
	if txErr != nil {
		if _, ok := txErr.(*ServiceError); ok {
			return nil, txErr
		}
		if errors.Is(txErr, gorm.ErrDuplicatedKey) {
			return nil, errConflict("Sesi setoran awal sedang disiapkan admin lain, coba sebentar lagi", nil)
		}
		return nil, errInternal("Gagal menyiapkan sesi setoran awal")
	}
	return hasil, nil
}

func (s *setoranService) rakitSesiSetoranAwal(bankID, adminID, userID string, tanggal time.Time) (*SesiSetoranAwalResult, error) {
	var hasil *SesiSetoranAwalResult
	err := s.db.Transaction(func(tx *gorm.DB) error {
		jadwal, err := s.jadwalSetoranAwal(tx, bankID, adminID, tanggal)
		if err != nil {
			return err
		}

		sesi, baru, err := s.sesiSetoranAwal(tx, jadwal.JadwalID, bankID, userID, tanggal)
		if err != nil {
			return err
		}

		hasil = &SesiSetoranAwalResult{
			PenimbanganID: sesi.PenimbanganID,
			JadwalID:      jadwal.JadwalID,
			TanggalSesi:   sesi.TanggalSesi,
			BaruDibuat:    baru,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return hasil, nil
}

func (s *setoranService) jadwalSetoranAwal(tx *gorm.DB, bankID, adminID string, tanggal time.Time) (*models.Jadwal, error) {
	jadwal, err := s.repo.FindJadwalSetoranAwal(tx, bankID, models.NamaJadwalSetoranAwal, tanggal)
	if err == nil {
		return jadwal, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errInternal("Gagal memeriksa jadwal setoran awal: " + err.Error())
	}

	jadwalID, err := idgen.GenerateJadwalID(tx, false, models.JadwalPenimbangan, bankID)
	if err != nil {
		return nil, errInternal("Gagal generate jadwal ID: " + err.Error())
	}

	tidakAktif := false
	tidakRutin := false
	baru := &models.Jadwal{
		JadwalID:          jadwalID,
		BankID:            bankID,
		JamMulai:          jamMulaiSetoranAwal,
		JamSelesai:        jamSelesaiSetoranAwal,
		JenisJadwal:       models.JadwalPenimbangan,
		IsActive:          &tidakAktif,
		IsRutin:           &tidakRutin,
		Tanggal:           &tanggal,
		NamaJadwalSpesial: models.NamaJadwalSetoranAwal,
		CreatedBy:         adminID,
	}
	if err := s.repo.CreateJadwal(tx, baru); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, err
		}
		return nil, errInternal("Gagal membuat jadwal setoran awal: " + err.Error())
	}
	return baru, nil
}

func (s *setoranService) sesiSetoranAwal(tx *gorm.DB, jadwalID, bankID, userID string, tanggal time.Time) (*models.Penimbangan, bool, error) {
	sesi, err := s.repo.FindPenimbanganJadwalTanggal(tx, jadwalID, tanggal)
	if err == nil {
		return sesi, false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, errInternal("Gagal memeriksa sesi setoran awal: " + err.Error())
	}

	penimbanganID, err := idgen.GeneratePenimbanganID(tx, bankID)
	if err != nil {
		return nil, false, errInternal("Gagal generate penimbangan ID: " + err.Error())
	}

	now := time.Now()
	baru := &models.Penimbangan{
		PenimbanganID:     penimbanganID,
		JadwalID:          &jadwalID,
		BankID:            &bankID,
		StartedBy:         &userID,
		StartedAt:         &now,
		EndedBy:           &userID,
		EndedAt:           &now,
		StatusPenimbangan: models.StatusSelesai,
		TanggalSesi:       tanggal,
		CreatedAt:         now,
	}
	if err := s.repo.CreatePenimbangan(tx, baru); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, false, err
		}
		return nil, false, errInternal("Gagal membuat sesi setoran awal: " + err.Error())
	}
	return baru, true, nil
}

func (s *setoranService) InputSetoranAwal(in InputSetoranAwalInput) (*InputSetoranResult, error) {
	if len(in.Items) == 0 {
		return nil, errBadRequest("Minimal satu jenis sampah harus diisi")
	}
	dipakai := make(map[string]bool, len(in.Items))
	for _, item := range in.Items {
		if item.Qty <= 0 {
			return nil, errBadRequest("Qty harus lebih dari 0")
		}
		if dipakai[item.SampahID] {
			return nil, errBadRequest("Jenis sampah yang sama tidak boleh diisi dua kali dalam satu setoran")
		}
		dipakai[item.SampahID] = true
		if _, err := s.repo.FindKatalogSampah(item.SampahID); err != nil {
			return nil, errBadRequest("Sampah tidak ditemukan: " + item.SampahID)
		}
	}

	nasabah, err := s.repo.FindNasabahWithUser(in.NasabahID)
	if err != nil {
		return nil, errNotFound("Nasabah tidak ditemukan")
	}
	if nasabah.StatusNasabah == models.Nonaktif {
		return nil, errForbidden("Nasabah berstatus nonaktif, setoran awal tidak bisa dicatat")
	}
	if nasabah.BankID != in.BankID {
		return nil, errForbidden("Nasabah tidak terdaftar di bank sampah ini")
	}

	admin, err := s.repo.FindAdminAktif(in.AdminID)
	if err != nil {
		return nil, errForbidden("Admin tidak aktif atau tidak ditemukan")
	}
	if nasabah.UserID == admin.UserID {
		return nil, errForbidden("Admin tidak boleh mengisi setoran awal untuk dirinya sendiri")
	}

	totalItem := len(in.Items)
	tanggal := tanggalSesiSetoranAwal()
	var setoranID string

	txErr := s.db.Transaction(func(tx *gorm.DB) error {
		jadwal, err := s.repo.FindJadwalSetoranAwal(tx, in.BankID, models.NamaJadwalSetoranAwal, tanggal)
		if err != nil {
			return errBadRequest("Jadwal setoran awal hari ini belum disiapkan")
		}
		sesi, err := s.repo.FindPenimbanganJadwalTanggal(tx, jadwal.JadwalID, tanggal)
		if err != nil {
			return errBadRequest("Sesi setoran awal hari ini belum disiapkan")
		}

		setoranID, err = idgen.GenerateSetoranID(tx, sesi.PenimbanganID)
		if err != nil {
			return errInternal("Gagal generate setoran ID: " + err.Error())
		}

		setoran := &models.SetoranNasabah{
			SetoranID:     setoranID,
			AdminID:       in.AdminID,
			NasabahID:     in.NasabahID,
			PenimbanganID: sesi.PenimbanganID,
			TotalItem:     totalItem,
		}
		if err := s.repo.CreateSetoran(tx, setoran); err != nil {
			return errInternal("Gagal menyimpan setoran awal")
		}

		for _, item := range in.Items {
			dilayani, err := s.repo.InsentifSampahDilayani(tx, in.BankID, item.SampahID)
			if err != nil {
				return errInternal("Gagal memeriksa jenis insentif sampah: " + err.Error())
			}
			if !dilayani {
				return errBadRequest("Bank sampah sudah tidak menerima setoran untuk jenis insentif sampah " + item.SampahID)
			}

			detail := &models.DetailSetoranNasabah{
				SetoranID: setoranID,
				SampahID:  item.SampahID,
				Qty:       item.Qty,
			}
			if err := s.repo.CreateDetailSetoran(tx, detail); err != nil {
				return errInternal("Gagal menyimpan detail setoran awal")
			}

			if err := s.repo.UpsertStokSampah(tx, in.BankID, item.SampahID, item.Qty); err != nil {
				return errInternal("Gagal mengupdate stok sampah")
			}

			tabunganID, err := idgen.GenerateTabunganID(tx, setoranID)
			if err != nil {
				return errInternal("Gagal generate tabungan ID: " + err.Error())
			}
			tabungan := &models.TabunganSampah{
				TabunganID: tabunganID,
				NasabahID:  &in.NasabahID,
				BankID:     &in.BankID,
				SampahID:   item.SampahID,
				Entitas:    models.EntitasNasabah,
				Qty:        item.Qty,
				SisaQty:    item.Qty,
				CreatedAt:  time.Now(),
				SourceID:   &setoranID,
			}
			if err := s.repo.CreateTabunganSampah(tx, tabungan); err != nil {
				return errInternal("Gagal menyimpan tabungan sampah")
			}
		}
		return nil
	})

	if txErr != nil {
		return nil, txErr
	}
	return &InputSetoranResult{SetoranID: setoranID, TotalItem: totalItem}, nil
}

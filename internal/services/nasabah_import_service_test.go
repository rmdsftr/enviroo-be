package services_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"enviroo-be/internal/adapters/mailer"
	"enviroo-be/internal/models"
	"enviroo-be/internal/services"
	"enviroo-be/internal/services/mocks"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/xuri/excelize/v2"
)

const nsbUserID2 = "1371010101010002"
const nsbEmail2 = "siti@mail.com"

func nsbFileImport(t *testing.T, baris ...[]interface{}) io.Reader {
	t.Helper()

	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)

	for i, kolom := range services.KolomImportNasabah {
		cell, err := excelize.CoordinatesToCellName(i+1, 1)
		if err != nil {
			t.Fatalf("CoordinatesToCellName: %v", err)
		}
		if err := f.SetCellValue(sheet, cell, kolom); err != nil {
			t.Fatalf("SetCellValue header: %v", err)
		}
	}

	for r, isi := range baris {
		for k, nilai := range isi {
			if nilai == nil {
				continue
			}
			cell, err := excelize.CoordinatesToCellName(k+1, r+2)
			if err != nil {
				t.Fatalf("CoordinatesToCellName: %v", err)
			}
			if err := f.SetCellValue(sheet, cell, nilai); err != nil {
				t.Fatalf("SetCellValue data: %v", err)
			}
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer: %v", err)
	}
	return buf
}

func nsbFileHeaderTertukar(t *testing.T) io.Reader {
	t.Helper()

	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)

	header := []string{"id_pengguna", "email", "nama", "no_whatsapp", "no_rekening", "saldo_rupiah", "saldo_poin"}
	for i, kolom := range header {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sheet, cell, kolom)
	}
	f.SetCellValue(sheet, "A2", nsbUserID)

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer: %v", err)
	}
	return buf
}

func nsbBarisImport(idPengguna, nama, email string) []interface{} {
	return []interface{}{idPengguna, nama, email, "081234567890", "", 50000, 120}
}

func nsbParse(t *testing.T, r io.Reader) []services.BarisImportNasabah {
	t.Helper()
	rows, err := services.ParseExcelNasabah(r)
	if err != nil {
		t.Fatalf("ParseExcelNasabah: %v", err)
	}
	return rows
}

func nsbSvcErr(t *testing.T, err error) *services.ServiceError {
	t.Helper()
	se, ok := err.(*services.ServiceError)
	if !ok {
		t.Fatalf("expected *services.ServiceError, got %T (%v)", err, err)
	}
	return se
}

func nsbSvcImport(t *testing.T) (sqlmock.Sqlmock, *mocks.MockNasabahRepo, chan string, services.NasabahService) {
	t.Helper()
	gdb, dbMock := newTestDB(t)
	repo := new(mocks.MockNasabahRepo)

	terkirim := make(chan string, 16)
	mailerMock := new(mocks.MockMailer)
	mailerMock.On("SendEmail", mock.Anything).Run(func(args mock.Arguments) {
		terkirim <- args.Get(0).(mailer.Params).To
	}).Return(nil).Maybe()

	install := new(mocks.MockLinkInstallProvider)
	install.On("InfoInstallTerbaru").Return(nil).Maybe()

	return dbMock, repo, terkirim, services.NewNasabahService(gdb, repo, mailerMock, install)
}

func nsbStubBacaImport(repo *mocks.MockNasabahRepo, users []models.User, pemakaiEmail []models.User, nasabah []models.Nasabah) {
	repo.On("FindBank", nsbBankBSU).Return(nsbBank(nsbBankBSU, models.BSU), nil)
	repo.On("FindUsersByIDs", mock.Anything).Return(users, nil)
	repo.On("FindUsersByEmails", mock.Anything).Return(pemakaiEmail, nil)
	repo.On("FindNasabahByUserIDs", mock.Anything).Return(nasabah, nil)
}

func nsbStubTulisImport(repo *mocks.MockNasabahRepo) {
	repo.On("CreateUser", mock.Anything, mock.Anything).Return(nil)
	repo.On("CreateNasabah", mock.Anything, mock.Anything).Return(nil)
	repo.On("FindRewardByNama", mock.Anything, models.RewardEnumUang).Return(nsbRewardUang(), nil)
	repo.On("FindRewardByNama", mock.Anything, models.RewardEnumBarang).Return(nsbRewardBarang(), nil)
	repo.On("CreateSaldoRekening", mock.Anything, mock.Anything).Return(nil)
	repo.On("CreateRiwayatSaldo", mock.Anything, mock.Anything).Return(nil)
	repo.On("DeleteAktivasiNasabahBelumDipakai", mock.Anything, mock.Anything).Return(nil)
}

func expectTxImport(m sqlmock.Sqlmock, jumlahBaris int) {
	m.ExpectBegin()
	for i := 0; i < jumlahBaris; i++ {
		for j := 0; j < 4; j++ {
			m.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		}
		m.ExpectExec("INSERT").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	m.ExpectCommit()
}

func nsbInputImport(rows []services.BarisImportNasabah) services.ImportNasabahInput {
	return services.ImportNasabahInput{BankID: nsbBankBSU, AdminID: nsbAdminID, Rows: rows}
}

func nsbTungguEmail(t *testing.T, terkirim chan string, jumlah int) []string {
	t.Helper()
	hasil := make([]string, 0, jumlah)
	for i := 0; i < jumlah; i++ {
		select {
		case to := <-terkirim:
			hasil = append(hasil, to)
		case <-time.After(2 * time.Second):
			t.Fatalf("email ke-%d tidak terkirim", i+1)
		}
	}
	return hasil
}

func TestParseExcelNasabah_HeaderTertukarDitolak(t *testing.T) {
	_, err := services.ParseExcelNasabah(nsbFileHeaderTertukar(t))

	assert.Equal(t, http.StatusBadRequest, nsbKode(t, err))
	assert.Contains(t, err.Error(), "Kolom ke-2")
}

func TestParseExcelNasabah_BukanFileExcel(t *testing.T) {
	_, err := services.ParseExcelNasabah(strings.NewReader("ini bukan file excel"))

	assert.Equal(t, http.StatusBadRequest, nsbKode(t, err))
}

func TestParseExcelNasabah_TanpaBarisData(t *testing.T) {
	_, err := services.ParseExcelNasabah(nsbFileImport(t))

	assert.Equal(t, http.StatusBadRequest, nsbKode(t, err))
	assert.Contains(t, err.Error(), "Tidak ada baris data")
}

func TestParseExcelNasabah_BarisKosongDiTengahDilewati(t *testing.T) {
	file := nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nil,
		nsbBarisImport(nsbUserID2, "Siti Aminah", nsbEmail2),
	)

	rows := nsbParse(t, file)

	assert.Len(t, rows, 2)
	assert.Equal(t, 2, rows[0].Baris)
	assert.Equal(t, 4, rows[1].Baris, "nomor baris mengikuti posisi asli di file")
}

func TestParseExcelNasabah_IDPenggunaSebagaiAngkaDitandaiError(t *testing.T) {
	file := nsbFileImport(t, []interface{}{int64(1371010101010001), "Budi Santoso", nsbEmail, "081234567890", "", 0, 0})

	rows := nsbParse(t, file)

	assert.Len(t, rows, 1)
	assert.Contains(t, rows[0].ErrorFormat, "Format kolom id_pengguna jadi Text")
}

func TestParseExcelNasabah_NoWhatsappSebagaiAngkaDitandaiError(t *testing.T) {
	file := nsbFileImport(t, []interface{}{nsbUserID, "Budi Santoso", nsbEmail, int64(81234567890), "", 0, 0})

	rows := nsbParse(t, file)

	assert.Len(t, rows, 1)
	assert.Contains(t, rows[0].ErrorFormat, "Format kolom no_whatsapp jadi Text")
}

func TestParseExcelNasabah_NoRekeningSebagaiAngkaDitandaiError(t *testing.T) {
	file := nsbFileImport(t, []interface{}{nsbUserID, "Budi Santoso", nsbEmail, "081234567890", int64(12345678), 0, 0})

	rows := nsbParse(t, file)

	assert.Len(t, rows, 1)
	assert.Contains(t, rows[0].ErrorFormat, "Format kolom no_rekening jadi Text")
}

func TestParseExcelNasabah_NoRekeningKosongTidakKenaGuard(t *testing.T) {
	file := nsbFileImport(t, []interface{}{nsbUserID, "Budi Santoso", nsbEmail, "081234567890", nil, 50000, 120})

	rows := nsbParse(t, file)

	assert.Len(t, rows, 1)
	assert.Empty(t, rows[0].ErrorFormat)
	assert.Equal(t, "", rows[0].NoRekening)
	assert.Equal(t, 50000.0, rows[0].SaldoRupiah)
}

func TestParseExcelNasabah_SaldoFormatIndonesia(t *testing.T) {
	file := nsbFileImport(t, []interface{}{nsbUserID, "Budi Santoso", nsbEmail, "081234567890", "", "1.500,75", nil})

	rows := nsbParse(t, file)

	assert.Len(t, rows, 1)
	assert.Equal(t, 1500.75, rows[0].SaldoRupiah)
	assert.Equal(t, float64(0), rows[0].SaldoPoin, "sel kosong dianggap nol")
}

func TestParseExcelNasabah_SaldoBukanAngkaDitandaiError(t *testing.T) {
	file := nsbFileImport(t, []interface{}{nsbUserID, "Budi Santoso", nsbEmail, "081234567890", "", "lima puluh ribu", 0})

	rows := nsbParse(t, file)

	assert.Len(t, rows, 1)
	assert.Contains(t, rows[0].ErrorFormat, "saldo_rupiah")
}

func TestParseExcelNasabah_EmailDinormalisasiKeHurufKecil(t *testing.T) {
	file := nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", "Budi@Mail.com"))

	rows := nsbParse(t, file)

	assert.Equal(t, nsbEmail, rows[0].Email)
}

func TestParseExcelNasabah_LebihDariBatasDitolak(t *testing.T) {
	baris := make([][]interface{}, 0, services.MaksBarisImportNasabah+1)
	for i := 0; i <= services.MaksBarisImportNasabah; i++ {
		idPengguna := fmt.Sprintf("13710101010%05d", i)
		baris = append(baris, nsbBarisImport(idPengguna, "Nasabah", fmt.Sprintf("nasabah%d@mail.com", i)))
	}

	_, err := services.ParseExcelNasabah(nsbFileImport(t, baris...))

	assert.Equal(t, http.StatusBadRequest, nsbKode(t, err))
	assert.Contains(t, err.Error(), "Maksimal")
}

func TestValidasiImport_SemuaBarisValid(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nsbBarisImport(nsbUserID2, "Siti Aminah", nsbEmail2),
	))

	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 2, laporan.Total)
	assert.Equal(t, 2, laporan.Valid)
	assert.Equal(t, 0, laporan.Error)
	assert.True(t, laporan.BisaDiimport)
	assert.Equal(t, services.JalurImportUserBaru, laporan.Baris[0].Jalur)
}

func TestValidasiImport_BankTidakDitemukan(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	repo.On("FindBank", nsbBankBSU).Return(nil, errors.New("not found"))

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.Nil(t, laporan)
	assert.Equal(t, http.StatusNotFound, nsbKode(t, err))
}

func TestValidasiImport_IDPenggunaTerlaluPanjang(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(strings.Repeat("9", 30), "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Error)
	assert.False(t, laporan.BisaDiimport)
	assert.Contains(t, laporan.Baris[0].Pesan, "maksimal 25 karakter")
}

func TestValidasiImport_IDPenggunaKosongPesanWajibDiisi(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, []interface{}{nil, "Budi Santoso", nsbEmail, "081234567890", nil, 0, 0}))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Error)
	assert.Equal(t, "ID Pengguna wajib diisi", laporan.Baris[0].Pesan)
}

func TestValidasiImport_IDPenggunaPendekTetapValid(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport("2211522030", "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Valid)
	assert.Equal(t, 0, laporan.Error)
	assert.True(t, laporan.BisaDiimport)
	assert.Equal(t, "2211522030", laporan.Baris[0].UserID)
}

func TestValidasiImport_IDPenggunaDobelDalamFile(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nsbBarisImport(nsbUserID, "Budi Lain", nsbEmail2),
	))

	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Error)
	assert.Equal(t, services.StatusBarisImportOK, laporan.Baris[0].Status)
	assert.Contains(t, laporan.Baris[1].Pesan, "baris 2")
}

func TestValidasiImport_EmailDobelDalamFile(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nsbBarisImport(nsbUserID2, "Siti Aminah", nsbEmail),
	))

	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Error)
	assert.Contains(t, laporan.Baris[1].Pesan, "baris 2")
}

func TestValidasiImport_EmailSudahDipakaiUserLain(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, []models.User{{UserID: nsbUserID2, Email: nsbEmail}}, nil)

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Error)
	assert.Contains(t, laporan.Baris[0].Pesan, "Email sudah digunakan")
}

func TestValidasiImport_FormatEmailTidakValid(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", "budi-mail-com")))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "Format email")
}

func TestValidasiImport_NamaWajibUntukUserBaru(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, []interface{}{nsbUserID, nil, nsbEmail, "081234567890", "", 0, 0}))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "Nama wajib diisi")
}

func TestValidasiImport_SaldoNegatif(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, []interface{}{nsbUserID, "Budi Santoso", nsbEmail, "081234567890", "", -1000, 0}))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "negatif")
}

func TestValidasiImport_UserLamaPakaiDataDariDatabase(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, []models.User{*nsbUser()}, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Nama Salah", "salah@mail.com")))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Valid)
	assert.Equal(t, services.JalurImportUserLama, laporan.Baris[0].Jalur)
	assert.Equal(t, "Budi Santoso", laporan.Baris[0].Nama)
	assert.Equal(t, nsbEmail, laporan.Baris[0].Email)
}

func TestValidasiImport_UserLamaPunyaNasabahAktif(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, []models.User{*nsbUser()}, nil, []models.Nasabah{*nsbNasabah(models.Aktif)})

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "nasabah aktif")
}

func TestValidasiImport_UserLamaPendingDiBankLain(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	lain := *nsbNasabah(models.Pending)
	lain.BankID = nsbBankBSI
	nsbStubBacaImport(repo, []models.User{*nsbUser()}, nil, []models.Nasabah{lain})

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "bank sampah lain")
}

func TestValidasiImport_UserLamaSudahTerdaftarDiBankIni(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, []models.User{*nsbUser()}, nil, []models.Nasabah{*nsbNasabah(models.Pending)})

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "sudah terdaftar sebagai nasabah di bank sampah ini")
}

func TestValidasiImport_UserLamaNonaktifDiBankIniDiarahkanKeAktivasi(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, []models.User{*nsbUser()}, nil, []models.Nasabah{*nsbNasabah(models.Nonaktif)})

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail)))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Contains(t, laporan.Baris[0].Pesan, "fitur aktivasi")
}

func TestValidasiImport_ErrorFormatDariParserDilaporkan(t *testing.T) {
	_, repo, _, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)

	rows := nsbParse(t, nsbFileImport(t, []interface{}{int64(1371010101010001), "Budi Santoso", nsbEmail, "081234567890", "", 0, 0}))
	laporan, err := svc.ValidasiImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, laporan.Error)
	assert.Contains(t, laporan.Baris[0].Pesan, "Format kolom id_pengguna jadi Text")
}

func TestImportNasabah_AdaSatuBarisErrorTidakMenyimpanApaPun(t *testing.T) {
	_, repo, terkirim, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)
	nsbStubTulisImport(repo)

	rows := nsbParse(t, nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nsbBarisImport(strings.Repeat("9", 30), "Siti Aminah", nsbEmail2),
	))

	hasil, err := svc.ImportNasabah(nsbInputImport(rows))

	assert.Nil(t, hasil)
	se := nsbSvcErr(t, err)
	assert.Equal(t, http.StatusUnprocessableEntity, se.Code)

	laporan, ok := se.Data["laporan"].(*services.HasilValidasiImport)
	assert.True(t, ok, "laporan validasi ikut dikirim ke client")
	assert.Equal(t, 1, laporan.Error)

	repo.AssertNotCalled(t, "CreateUser", mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "CreateNasabah", mock.Anything, mock.Anything)
	assert.Len(t, terkirim, 0, "tidak ada email aktivasi yang dikirim")
}

func TestImportNasabah_SemuaValidTersimpanDanEmailTerkirim(t *testing.T) {
	dbMock, repo, terkirim, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)
	nsbStubTulisImport(repo)
	expectTxImport(dbMock, 2)

	rows := nsbParse(t, nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nsbBarisImport(nsbUserID2, "Siti Aminah", nsbEmail2),
	))

	hasil, err := svc.ImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 2, hasil.Total)
	assert.Equal(t, 2, hasil.Berhasil)
	assert.Len(t, hasil.NasabahID, 2)

	repo.AssertNumberOfCalls(t, "CreateUser", 2)
	repo.AssertNumberOfCalls(t, "CreateNasabah", 2)
	repo.AssertNumberOfCalls(t, "CreateSaldoRekening", 4)

	assert.ElementsMatch(t, []string{nsbEmail, nsbEmail2}, nsbTungguEmail(t, terkirim, 2))
	assert.NoError(t, dbMock.ExpectationsWereMet())
}

func TestImportNasabah_UserLamaTidakMembuatUserBaru(t *testing.T) {
	dbMock, repo, terkirim, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, []models.User{*nsbUser()}, nil, nil)
	nsbStubTulisImport(repo)
	expectTxImport(dbMock, 1)

	rows := nsbParse(t, nsbFileImport(t, nsbBarisImport(nsbUserID, "Nama Salah", "salah@mail.com")))

	hasil, err := svc.ImportNasabah(nsbInputImport(rows))

	assert.NoError(t, err)
	assert.Equal(t, 1, hasil.Berhasil)
	repo.AssertNotCalled(t, "CreateUser", mock.Anything, mock.Anything)
	assert.Equal(t, []string{nsbEmail}, nsbTungguEmail(t, terkirim, 1), "email dikirim ke alamat milik user yang tersimpan")
}

func TestImportNasabah_GagalDiTengahTransaksiRollbackTanpaEmail(t *testing.T) {
	dbMock, repo, terkirim, svc := nsbSvcImport(t)
	nsbStubBacaImport(repo, nil, nil, nil)
	repo.On("CreateUser", mock.Anything, mock.Anything).Return(nil)
	repo.On("CreateNasabah", mock.Anything, mock.Anything).Return(errors.New("db error"))

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"nasabah_id"}))
	dbMock.ExpectRollback()

	rows := nsbParse(t, nsbFileImport(t,
		nsbBarisImport(nsbUserID, "Budi Santoso", nsbEmail),
		nsbBarisImport(nsbUserID2, "Siti Aminah", nsbEmail2),
	))

	hasil, err := svc.ImportNasabah(nsbInputImport(rows))

	assert.Nil(t, hasil)
	assert.Equal(t, http.StatusInternalServerError, nsbKode(t, err))
	repo.AssertNumberOfCalls(t, "CreateNasabah", 1)
	assert.Len(t, terkirim, 0)
	assert.NoError(t, dbMock.ExpectationsWereMet())
}

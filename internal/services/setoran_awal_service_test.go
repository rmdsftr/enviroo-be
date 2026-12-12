package services_test

import (
	"errors"
	"testing"
	"time"

	"enviroo-be/internal/models"
	"enviroo-be/internal/services"
	"enviroo-be/internal/services/mocks"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"gorm.io/gorm"
)

func awalNasabah(status models.StatusAkun) *models.Nasabah {
	return &models.Nasabah{
		NasabahID:     "NSB-001",
		BankID:        "BSM-001",
		UserID:        "USR-NSB-001",
		StatusNasabah: status,
		User:          models.User{UserID: "USR-NSB-001", Nama: "Budi Nasabah"},
	}
}

func awalTanggal() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

func awalJadwal() *models.Jadwal {
	tanggal := awalTanggal()
	return &models.Jadwal{
		JadwalID:          "KTBSM-0010001",
		BankID:            "BSM-001",
		JenisJadwal:       models.JadwalPenimbangan,
		Tanggal:           &tanggal,
		NamaJadwalSpesial: models.NamaJadwalSetoranAwal,
	}
}

func awalSesi() *models.Penimbangan {
	bID := "BSM-001"
	jID := "KTBSM-0010001"
	return &models.Penimbangan{
		PenimbanganID:     "BSM-00126121101",
		JadwalID:          &jID,
		BankID:            &bID,
		StatusPenimbangan: models.StatusSelesai,
	}
}

func awalItem() []services.ItemSetoranReq {
	return []services.ItemSetoranReq{{SampahID: "SMP-001", Qty: 2}}
}

func awalInput() services.InputSetoranAwalInput {
	return services.InputSetoranAwalInput{
		BankID:    "BSM-001",
		NasabahID: "NSB-001",
		AdminID:   "ADM-001",
		Items:     awalItem(),
	}
}

func TestSiapkanSesiSetoranAwal_JadwalBelumAdaDibuatBaru(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	var jadwalDibuat *models.Jadwal
	var sesiDibuat *models.Penimbangan

	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindBankSampah", "BSM-001").Return(&models.BankSampah{BankID: "BSM-001"}, nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(nil, gorm.ErrRecordNotFound)
	repo.On("CreateJadwal", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { jadwalDibuat = args.Get(1).(*models.Jadwal) }).
		Return(nil)
	repo.On("FindPenimbanganJadwalTanggal", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, gorm.ErrRecordNotFound)
	repo.On("CreatePenimbangan", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { sesiDibuat = args.Get(1).(*models.Penimbangan) }).
		Return(nil)

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"jadwal_id"}))
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"penimbangan_id"}))
	dbMock.ExpectCommit()

	hasil, err := svc.SiapkanSesiSetoranAwal("BSM-001", "ADM-001")

	assert.NoError(t, err)
	assert.NotNil(t, hasil)
	assert.True(t, hasil.BaruDibuat)
	assert.NotEmpty(t, hasil.PenimbanganID)

	assert.NotNil(t, jadwalDibuat)
	assert.Equal(t, models.NamaJadwalSetoranAwal, jadwalDibuat.NamaJadwalSpesial)
	assert.Equal(t, models.JadwalPenimbangan, jadwalDibuat.JenisJadwal)
	assert.False(t, *jadwalDibuat.IsActive, "jadwal setoran awal harus nonaktif biar tidak dipungut worker H-1")
	assert.False(t, *jadwalDibuat.IsRutin)
	assert.NotNil(t, jadwalDibuat.Tanggal, "pola_jadwal_check menolak jadwal non-rutin yang tanggalnya NULL")
	assert.Nil(t, jadwalDibuat.Hari, "pola_jadwal_check menolak jadwal non-rutin yang hari-nya terisi")
	assert.Nil(t, jadwalDibuat.MingguKe, "pola_jadwal_check menolak jadwal non-rutin yang minggu_ke-nya terisi")
	assert.Equal(t, awalTanggal(), *jadwalDibuat.Tanggal)

	assert.NotNil(t, sesiDibuat)
	assert.Equal(t, models.StatusSelesai, sesiDibuat.StatusPenimbangan,
		"sesi harus lahir selesai biar tidak disabet TutupSesiTerlewat")
	assert.Equal(t, *jadwalDibuat.Tanggal, sesiDibuat.TanggalSesi,
		"jadwal dan sesinya harus jatuh di tanggal yang sama")
	repo.AssertExpectations(t)
}

func TestSiapkanSesiSetoranAwal_JadwalBentrokDicobaUlang(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindBankSampah", "BSM-001").Return(&models.BankSampah{BankID: "BSM-001"}, nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(nil, gorm.ErrRecordNotFound).Once()
	repo.On("CreateJadwal", mock.Anything, mock.Anything).Return(gorm.ErrDuplicatedKey).Once()
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(awalJadwal(), nil).Once()
	repo.On("FindPenimbanganJadwalTanggal", mock.Anything, "KTBSM-0010001", awalTanggal()).
		Return(awalSesi(), nil)

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"jadwal_id"}))
	dbMock.ExpectRollback()
	dbMock.ExpectBegin()
	dbMock.ExpectCommit()

	hasil, err := svc.SiapkanSesiSetoranAwal("BSM-001", "ADM-001")

	assert.NoError(t, err)
	assert.NotNil(t, hasil)
	assert.Equal(t, "KTBSM-0010001", hasil.JadwalID)
	assert.False(t, hasil.BaruDibuat)
	repo.AssertExpectations(t)
}

func TestSiapkanSesiSetoranAwal_BentrokTerusDitolakRapi(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindBankSampah", "BSM-001").Return(&models.BankSampah{BankID: "BSM-001"}, nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(nil, gorm.ErrRecordNotFound)
	repo.On("CreateJadwal", mock.Anything, mock.Anything).Return(gorm.ErrDuplicatedKey)

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"jadwal_id"}))
	dbMock.ExpectRollback()
	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"jadwal_id"}))
	dbMock.ExpectRollback()

	hasil, err := svc.SiapkanSesiSetoranAwal("BSM-001", "ADM-001")

	assert.Nil(t, hasil)
	assert.Error(t, err)
	svcErr, ok := err.(*services.ServiceError)
	assert.True(t, ok)
	assert.Equal(t, 409, svcErr.Code)
	repo.AssertExpectations(t)
}

func TestSiapkanSesiSetoranAwal_JadwalSudahAdaDipakaiUlang(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindBankSampah", "BSM-001").Return(&models.BankSampah{BankID: "BSM-001"}, nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(awalJadwal(), nil)
	repo.On("FindPenimbanganJadwalTanggal", mock.Anything, "KTBSM-0010001", mock.Anything).
		Return(nil, gorm.ErrRecordNotFound)
	repo.On("CreatePenimbangan", mock.Anything, mock.Anything).Return(nil)

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"penimbangan_id"}))
	dbMock.ExpectCommit()

	hasil, err := svc.SiapkanSesiSetoranAwal("BSM-001", "ADM-001")

	assert.NoError(t, err)
	assert.Equal(t, "KTBSM-0010001", hasil.JadwalID)
	repo.AssertNotCalled(t, "CreateJadwal", mock.Anything, mock.Anything)
}

func TestSiapkanSesiSetoranAwal_SesiHariIniSudahAdaDikembalikan(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindBankSampah", "BSM-001").Return(&models.BankSampah{BankID: "BSM-001"}, nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(awalJadwal(), nil)
	repo.On("FindPenimbanganJadwalTanggal", mock.Anything, "KTBSM-0010001", mock.Anything).
		Return(awalSesi(), nil)

	dbMock.ExpectBegin()
	dbMock.ExpectCommit()

	hasil, err := svc.SiapkanSesiSetoranAwal("BSM-001", "ADM-001")

	assert.NoError(t, err)
	assert.False(t, hasil.BaruDibuat)
	assert.Equal(t, "BSM-00126121101", hasil.PenimbanganID)
	repo.AssertNotCalled(t, "CreateJadwal", mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "CreatePenimbangan", mock.Anything, mock.Anything)
}

func TestSiapkanSesiSetoranAwal_AdminTidakAktifDitolak(t *testing.T) {
	_, repo, _, svc := newSetoranSvc(t)

	repo.On("FindAdminAktif", "ADM-XXX").Return(nil, errors.New("not found"))

	hasil, err := svc.SiapkanSesiSetoranAwal("BSM-001", "ADM-XXX")

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Admin tidak aktif")
}

func TestInputSetoranAwal_NasabahPendingDiterima(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	var tabungan *models.TabunganSampah

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)
	repo.On("FindNasabahWithUser", "NSB-001").Return(awalNasabah(models.Pending), nil)
	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(awalJadwal(), nil)
	repo.On("FindPenimbanganJadwalTanggal", mock.Anything, "KTBSM-0010001", mock.Anything).
		Return(awalSesi(), nil)
	repo.On("CreateSetoran", mock.Anything, mock.Anything).Return(nil)
	repo.On("CreateDetailSetoran", mock.Anything, mock.Anything).Return(nil)
	repo.On("UpsertStokSampah", mock.Anything, "BSM-001", "SMP-001", float64(2)).Return(nil)
	repo.On("CreateTabunganSampah", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { tabungan = args.Get(1).(*models.TabunganSampah) }).
		Return(nil)

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"setoran_id"}))
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"tabungan_id"}))
	dbMock.ExpectCommit()

	hasil, err := svc.InputSetoranAwal(awalInput())

	assert.NoError(t, err)
	assert.NotNil(t, hasil)
	assert.Equal(t, 1, hasil.TotalItem)
	assert.NotEmpty(t, hasil.SetoranID)

	assert.NotNil(t, tabungan)
	assert.Equal(t, float64(2), tabungan.Qty)
	assert.Equal(t, tabungan.Qty, tabungan.SisaQty, "sisa_qty harus penuh biar ikut terjual dan terbagi hasil")
	assert.Equal(t, models.EntitasNasabah, tabungan.Entitas)
	repo.AssertExpectations(t)
}

func TestInputSetoranAwal_NasabahNonaktifDitolak(t *testing.T) {
	_, repo, _, svc := newSetoranSvc(t)

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)
	repo.On("FindNasabahWithUser", "NSB-001").Return(awalNasabah(models.Nonaktif), nil)

	hasil, err := svc.InputSetoranAwal(awalInput())

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "nonaktif")
	repo.AssertNotCalled(t, "CreateSetoran", mock.Anything, mock.Anything)
}

func TestInputSetoranAwal_NasabahBedaBankDitolak(t *testing.T) {
	_, repo, _, svc := newSetoranSvc(t)

	lain := awalNasabah(models.Aktif)
	lain.BankID = "BSM-999"

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)
	repo.On("FindNasabahWithUser", "NSB-001").Return(lain, nil)

	hasil, err := svc.InputSetoranAwal(awalInput())

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "bank sampah ini")
}

func TestInputSetoranAwal_AdminUntukDirinyaSendiriDitolak(t *testing.T) {
	_, repo, _, svc := newSetoranSvc(t)

	bID := "BSM-001"
	adminSamaUser := &models.Admin{AdminID: "ADM-001", BankID: &bID, UserID: "USR-NSB-001"}

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)
	repo.On("FindNasabahWithUser", "NSB-001").Return(awalNasabah(models.Aktif), nil)
	repo.On("FindAdminAktif", "ADM-001").Return(adminSamaUser, nil)

	hasil, err := svc.InputSetoranAwal(awalInput())

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "dirinya sendiri")
}

func TestInputSetoranAwal_ItemsKosongDitolak(t *testing.T) {
	_, _, _, svc := newSetoranSvc(t)

	in := awalInput()
	in.Items = nil

	hasil, err := svc.InputSetoranAwal(in)

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Minimal satu jenis sampah")
}

func TestInputSetoranAwal_QtyNolDitolak(t *testing.T) {
	_, _, _, svc := newSetoranSvc(t)

	in := awalInput()
	in.Items = []services.ItemSetoranReq{{SampahID: "SMP-001", Qty: 0}}

	hasil, err := svc.InputSetoranAwal(in)

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Qty harus lebih dari 0")
}

func TestInputSetoranAwal_SesiBelumDisiapkanDitolak(t *testing.T) {
	dbMock, repo, _, svc := newSetoranSvc(t)

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)
	repo.On("FindNasabahWithUser", "NSB-001").Return(awalNasabah(models.Aktif), nil)
	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(nil, gorm.ErrRecordNotFound)

	dbMock.ExpectBegin()
	dbMock.ExpectRollback()

	hasil, err := svc.InputSetoranAwal(awalInput())

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "belum disiapkan")
	repo.AssertNotCalled(t, "CreateSetoran", mock.Anything, mock.Anything)
}

func TestInputSetoranAwal_InsentifNonaktifDitolak(t *testing.T) {
	gdb, dbMock := newTestDB(t)
	repo := new(mocks.MockSetoranRepo)
	notif := new(mocks.MockNotifSvc)
	svc := services.NewSetoranService(gdb, repo, notif)

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)
	repo.On("FindNasabahWithUser", "NSB-001").Return(awalNasabah(models.Aktif), nil)
	repo.On("FindAdminAktif", "ADM-001").Return(setoranAdmin(), nil)
	repo.On("FindJadwalSetoranAwal", mock.Anything, "BSM-001", models.NamaJadwalSetoranAwal, awalTanggal()).
		Return(awalJadwal(), nil)
	repo.On("FindPenimbanganJadwalTanggal", mock.Anything, "KTBSM-0010001", mock.Anything).
		Return(awalSesi(), nil)
	repo.On("CreateSetoran", mock.Anything, mock.Anything).Return(nil)
	repo.On("InsentifSampahDilayani", mock.Anything, "BSM-001", "SMP-001").Return(false, nil)

	dbMock.ExpectBegin()
	dbMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"setoran_id"}))
	dbMock.ExpectRollback()

	hasil, err := svc.InputSetoranAwal(awalInput())

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "tidak menerima setoran")
	repo.AssertNotCalled(t, "UpsertStokSampah", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "CreateTabunganSampah", mock.Anything, mock.Anything)
}

func TestInputSetoranAwal_SampahDuplikatDitolak(t *testing.T) {
	_, repo, _, svc := newSetoranSvc(t)

	repo.On("FindKatalogSampah", "SMP-001").Return(&models.KatalogSampah{SampahID: "SMP-001"}, nil)

	in := awalInput()
	in.Items = []services.ItemSetoranReq{
		{SampahID: "SMP-001", Qty: 2},
		{SampahID: "SMP-001", Qty: 3},
	}

	hasil, err := svc.InputSetoranAwal(in)

	assert.Nil(t, hasil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "dua kali")
	repo.AssertNotCalled(t, "CreateSetoran", mock.Anything, mock.Anything)
}

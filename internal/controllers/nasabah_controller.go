package controllers

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"enviroo-be/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

type NasabahController struct {
	Svc services.NasabahService
	BankSvc services.BankService
}

func NewNasabahController(svc services.NasabahService, bankSvc services.BankService) *NasabahController {
	return &NasabahController{Svc: svc, BankSvc: bankSvc}
}

type AddNasabahRequest struct {
	UserID      string  `json:"user_id" binding:"required"`
	Nama        string  `json:"nama" binding:"required"`
	Email       string  `json:"email" binding:"required,email"`
	NoWhatsapp  string  `json:"no_whatsapp" binding:"required"`
	BankID      string  `json:"bank_id" binding:"required"`
	AdminID     string  `json:"admin_id" binding:"required"`
	NoRekening  string  `json:"no_rekening"`
	SaldoRupiah float64 `json:"saldo_rupiah"`
	SaldoPoin   float64 `json:"saldo_poin"`
}

func (nc *NasabahController) AddNewNasabah(c *gin.Context) {
	var req AddNasabahRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	nasabah, err := nc.Svc.DaftarNasabahBaru(services.DaftarNasabahBaruInput{
		UserID:      req.UserID,
		Nama:        req.Nama,
		Email:       req.Email,
		NoWhatsapp:  req.NoWhatsapp,
		BankID:      req.BankID,
		AdminID:     req.AdminID,
		NoRekening:  req.NoRekening,
		SaldoRupiah: req.SaldoRupiah,
		SaldoPoin:   req.SaldoPoin,
	})
	if err := handleServiceError(c, err); err != nil {
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Nasabah created successfully. Activation email sent.",
		"data":    nasabah,
	})
}

type AddNasabahOldUserRequest struct {
	UserID      string  `json:"user_id" binding:"required"`
	BankID      string  `json:"bank_id" binding:"required"`
	AdminID     string  `json:"admin_id" binding:"required"`
	NoRekening  string  `json:"no_rekening"`
	SaldoRupiah float64 `json:"saldo_rupiah"`
	SaldoPoin   float64 `json:"saldo_poin"`
}

func (nc *NasabahController) AddNewNasabahOldUser(c *gin.Context) {
	var req AddNasabahOldUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	nasabah, err := nc.Svc.DaftarNasabahUserLama(services.DaftarNasabahUserLamaInput{
		UserID:      req.UserID,
		BankID:      req.BankID,
		AdminID:     req.AdminID,
		NoRekening:  req.NoRekening,
		SaldoRupiah: req.SaldoRupiah,
		SaldoPoin:   req.SaldoPoin,
	})
	if err := handleServiceError(c, err); err != nil {
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Nasabah created successfully. Activation email sent.",
		"data":    nasabah,
	})
}

func (nc *NasabahController) GetAfiliasi(c *gin.Context) {
	banks, err := nc.BankSvc.ListSemuaBank()
	if err := handleServiceError(c, err); err != nil {
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Afiliasi retrieved successfully",
		"data":    banks,
	})
}

func (nc *NasabahController) DeleteNasabah(c *gin.Context) {
	if err := handleServiceError(c, nc.Svc.HapusNasabah(c.Param("nasabah_id"))); err != nil {
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Nasabah deleted successfully"})
}

const maksUkuranFileImportNasabah = 2 << 20

func (nc *NasabahController) bacaFileImportNasabah(c *gin.Context) (services.ImportNasabahInput, bool) {
	var in services.ImportNasabahInput

	bankID := strings.TrimSpace(c.PostForm("bank_id"))
	adminID := strings.TrimSpace(c.PostForm("admin_id"))
	if bankID == "" || adminID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bank_id dan admin_id wajib diisi"})
		return in, false
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File Excel wajib diunggah pada field 'file'"})
		return in, false
	}
	if strings.ToLower(filepath.Ext(fileHeader.Filename)) != ".xlsx" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File harus berformat .xlsx"})
		return in, false
	}
	if fileHeader.Size > maksUkuranFileImportNasabah {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ukuran file maksimal 2 MB"})
		return in, false
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Gagal membuka file yang diunggah"})
		return in, false
	}
	defer file.Close()

	rows, parseErr := services.ParseExcelNasabah(file)
	if err := handleServiceError(c, parseErr); err != nil {
		return in, false
	}

	in.BankID = bankID
	in.AdminID = adminID
	in.Rows = rows
	return in, true
}

func (nc *NasabahController) PreviewImportNasabah(c *gin.Context) {
	in, ok := nc.bacaFileImportNasabah(c)
	if !ok {
		return
	}

	laporan, err := nc.Svc.ValidasiImportNasabah(in)
	if err := handleServiceError(c, err); err != nil {
		return
	}

	pesan := fmt.Sprintf("%d dari %d baris siap diimport", laporan.Valid, laporan.Total)
	if !laporan.BisaDiimport {
		pesan = fmt.Sprintf("%d baris masih error, perbaiki dulu sebelum import", laporan.Error)
	}

	c.JSON(http.StatusOK, gin.H{
		"message": pesan,
		"data":    laporan,
	})
}

func (nc *NasabahController) ImportNasabah(c *gin.Context) {
	in, ok := nc.bacaFileImportNasabah(c)
	if !ok {
		return
	}

	hasil, err := nc.Svc.ImportNasabah(in)
	if err := handleServiceError(c, err); err != nil {
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": fmt.Sprintf("%d nasabah berhasil didaftarkan. Email aktivasi sedang dikirim.", hasil.Berhasil),
		"data":    hasil,
	})
}

func (nc *NasabahController) DownloadTemplateImportNasabah(c *gin.Context) {
	f := excelize.NewFile()
	defer f.Close()

	sheet := "Import Nasabah"
	f.SetSheetName("Sheet1", sheet)

	styleHeader, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"2E7D32"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "FFFFFF", Style: 1},
			{Type: "right", Color: "FFFFFF", Style: 1},
		},
	})
	styleTeks, _ := f.NewStyle(&excelize.Style{NumFmt: 49})

	cols := []string{"A", "B", "C", "D", "E", "F", "G"}
	lebar := []float64{22, 28, 30, 18, 20, 16, 14}
	for i, kolom := range services.KolomImportNasabah {
		cell := fmt.Sprintf("%s1", cols[i])
		f.SetCellValue(sheet, cell, kolom)
		f.SetCellStyle(sheet, cell, cell, styleHeader)
		f.SetColWidth(sheet, cols[i], cols[i], lebar[i])
	}
	f.SetRowHeight(sheet, 1, 25)
	for _, kolom := range services.KolomTeksImportNasabah {
		f.SetCellStyle(sheet,
			fmt.Sprintf("%s2", kolom.Huruf),
			fmt.Sprintf("%s%d", kolom.Huruf, services.MaksBarisImportNasabah+1),
			styleTeks)
	}

	petunjuk := "Petunjuk"
	if _, err := f.NewSheet(petunjuk); err == nil {
		styleJudul, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 12}})
		f.SetColWidth(petunjuk, "A", "A", 110)
		f.SetCellValue(petunjuk, "A1", "Cara mengisi template import nasabah")
		f.SetCellStyle(petunjuk, "A1", "A1", styleJudul)

		baris := []string{
			"1. Jangan mengubah, menambah, atau menukar urutan kolom pada sheet 'Import Nasabah'.",
			"2. Kolom id_pengguna, no_whatsapp, dan no_rekening harus diformat sebagai Text karena isinya bisa diawali angka 0. Kalau diisi sebagai angka, angka 0 di depan atau digit belakangnya bisa berubah dan baris itu akan ditolak.",
			"3. Kolom id_pengguna wajib diisi, maksimal 25 karakter. Isinya menyesuaikan instansi: NIK, NIM, nomor induk pegawai, atau nomor lain yang dipakai bank sampah Anda.",
			"4. Kolom nama, email, dan no_whatsapp hanya dipakai untuk ID Pengguna yang belum pernah terdaftar. Kalau ID-nya sudah terdaftar, data tersebut diambil dari akun yang ada.",
			"5. Kolom no_rekening boleh dikosongkan, nanti diisi otomatis dengan ID nasabah.",
			"6. Kolom saldo_rupiah dan saldo_poin boleh dikosongkan, dianggap 0. Jangan diisi angka negatif.",
			fmt.Sprintf("7. Maksimal %d baris data per file. Kalau lebih, bagi jadi beberapa file.", services.MaksBarisImportNasabah),
			"8. Import hanya diproses kalau semua baris lolos validasi. Kalau ada satu baris error, tidak ada nasabah yang didaftarkan.",
			"9. Gunakan menu preview dulu untuk mengecek isi file sebelum benar-benar mengimport, karena email aktivasi langsung terkirim setelah import berhasil.",
		}
		for i, teks := range baris {
			f.SetCellValue(petunjuk, fmt.Sprintf("A%d", i+3), teks)
		}
	}

	f.SetActiveSheet(0)

	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="template-import-nasabah.xlsx"`)
	c.Header("Cache-Control", "no-cache")

	if err := f.Write(c.Writer); err != nil {
		fmt.Printf("[Import Nasabah] Gagal menulis template Excel: %v\n", err)
	}
}

package services

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"enviroo-be/internal/utils"

	"github.com/xuri/excelize/v2"
)

const MaksBarisImportNasabah = 200

var KolomImportNasabah = []string{"id_pengguna", "nama", "email", "no_whatsapp", "no_rekening", "saldo_rupiah", "saldo_poin"}

var KolomTeksImportNasabah = []struct {
	Huruf string
	Nama  string
	Idx   int
}{
	{Huruf: "A", Nama: "id_pengguna", Idx: 0},
	{Huruf: "D", Nama: "no_whatsapp", Idx: 3},
	{Huruf: "E", Nama: "no_rekening", Idx: 4},
}

type BarisImportNasabah struct {
	Baris       int
	UserID      string
	Nama        string
	Email       string
	NoWhatsapp  string
	NoRekening  string
	SaldoRupiah float64
	SaldoPoin   float64
	ErrorFormat string
}

func ParseExcelNasabah(r io.Reader) ([]BarisImportNasabah, error) {
	f, err := excelize.OpenReader(r)
	if err != nil {
		return nil, errBadRequest("File tidak bisa dibaca sebagai Excel. Pastikan file berformat .xlsx")
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errBadRequest("File Excel tidak memiliki sheet")
	}
	sheet := sheets[0]

	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, errBadRequest("Gagal membaca isi sheet: " + err.Error())
	}
	if len(rows) == 0 {
		return nil, errBadRequest("Sheet pertama kosong, header tidak ditemukan")
	}
	if err := validasiHeaderImport(rows[0]); err != nil {
		return nil, err
	}

	hasil := make([]BarisImportNasabah, 0, len(rows)-1)
	for i := 1; i < len(rows); i++ {
		if barisImportKosong(rows[i]) {
			continue
		}
		if len(hasil) >= MaksBarisImportNasabah {
			return nil, errBadRequest(fmt.Sprintf("Maksimal %d baris data per file. Bagi daftarnya jadi beberapa file", MaksBarisImportNasabah))
		}

		nomorBaris := i + 1
		baris := BarisImportNasabah{
			Baris:      nomorBaris,
			UserID:     selImport(rows[i], 0),
			Nama:       selImport(rows[i], 1),
			Email:      strings.ToLower(selImport(rows[i], 2)),
			NoWhatsapp: selImport(rows[i], 3),
			NoRekening: selImport(rows[i], 4),
		}

		for _, kolom := range KolomTeksImportNasabah {
			if selImport(rows[i], kolom.Idx) == "" {
				continue
			}
			if !selTeksImport(f, sheet, fmt.Sprintf("%s%d", kolom.Huruf, nomorBaris)) {
				baris.ErrorFormat = fmt.Sprintf("Kolom %s tidak terbaca sebagai teks sehingga angka 0 di depan atau digit belakangnya bisa berubah. Format kolom %s jadi Text lalu isi ulang nilainya", kolom.Nama, kolom.Nama)
				break
			}
		}
		if baris.ErrorFormat != "" {
			hasil = append(hasil, baris)
			continue
		}

		saldoRupiah, errRupiah := parseAngkaImport(selImport(rows[i], 5))
		if errRupiah != nil {
			baris.ErrorFormat = "Kolom saldo_rupiah bukan angka yang valid"
			hasil = append(hasil, baris)
			continue
		}
		saldoPoin, errPoin := parseAngkaImport(selImport(rows[i], 6))
		if errPoin != nil {
			baris.ErrorFormat = "Kolom saldo_poin bukan angka yang valid"
			hasil = append(hasil, baris)
			continue
		}

		baris.SaldoRupiah = saldoRupiah
		baris.SaldoPoin = saldoPoin
		hasil = append(hasil, baris)
	}

	if len(hasil) == 0 {
		return nil, errBadRequest("Tidak ada baris data yang bisa dibaca dari file")
	}
	return hasil, nil
}

func validasiHeaderImport(header []string) error {
	for i, kolom := range KolomImportNasabah {
		if utils.NormalizeString(selImport(header, i)) != utils.NormalizeString(kolom) {
			return errBadRequest(fmt.Sprintf("Header tidak sesuai. Kolom ke-%d harus '%s'. Gunakan template import yang disediakan", i+1, kolom))
		}
	}
	return nil
}

func selTeksImport(f *excelize.File, sheet, cell string) bool {
	tipe, err := f.GetCellType(sheet, cell)
	if err != nil {
		return false
	}
	return tipe == excelize.CellTypeInlineString || tipe == excelize.CellTypeSharedString
}

func selImport(kolom []string, idx int) string {
	if idx >= len(kolom) {
		return ""
	}
	return strings.TrimSpace(kolom[idx])
}

func barisImportKosong(kolom []string) bool {
	for _, sel := range kolom {
		if strings.TrimSpace(sel) != "" {
			return false
		}
	}
	return true
}

func parseAngkaImport(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}

	s = strings.ReplaceAll(s, "Rp", "")
	s = strings.ReplaceAll(s, "rp", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "_", "")

	switch {
	case strings.Contains(s, ",") && strings.Contains(s, "."):
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(s, ".", "")
			s = strings.ReplaceAll(s, ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	case strings.Contains(s, ","):
		s = strings.ReplaceAll(s, ",", ".")
	case strings.Count(s, ".") > 1:
		s = strings.ReplaceAll(s, ".", "")
	}

	nilai, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return utils.Round4(nilai), nil
}

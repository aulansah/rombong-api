# Isi database kosong dengan 3 kategori dan 7 produk contoh lewat API.
# Jalankan setelah backend menyala:  .\scripts\seed-produk.ps1
# Cukup sekali; kalau diulang, kategori yang sama ditolak (409).
$base = "http://localhost:8080/api/v1"
$login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType "application/json" `
  -Body (@{ email = "admin@example.com"; password = "Admin12345" } | ConvertTo-Json)
$h = @{ Authorization = "Bearer " + $login.data.tokens.access_token }

function New-Category($name) {
  $r = Invoke-RestMethod -Method Post -Uri "$base/categories" -Headers $h -ContentType "application/json" `
    -Body (@{ name = $name } | ConvertTo-Json)
  return $r.data.id
}
$minuman = New-Category "Minuman"
$snack   = New-Category "Makanan Ringan"
$dapur   = New-Category "Perlengkapan Dapur"

$produk = @(
  @{ name = "Kopi Arabika Gayo 250g";     price = 85000;  stock = 24; category_id = $minuman; description = "Biji kopi single origin dari Gayo, sangrai medium." },
  @{ name = "Teh Hijau Melati 100g";      price = 32000;  stock = 40; category_id = $minuman; description = "Teh hijau dengan bunga melati asli." },
  @{ name = "Cokelat Bubuk Premium 200g"; price = 54000;  stock = 15; category_id = $minuman; description = "Kakao murni tanpa gula tambahan." },
  @{ name = "Keripik Singkong Balado";    price = 18000;  stock = 60; category_id = $snack;   description = "Keripik singkong renyah bumbu balado." },
  @{ name = "Kacang Mete Panggang 250g";  price = 76000;  stock = 12; category_id = $snack;   description = "Mete dipanggang tanpa minyak." },
  @{ name = "French Press 600ml";         price = 149000; stock = 8;  category_id = $dapur;   description = "Kaca borosilikat, saringan stainless." },
  @{ name = "Edisi Terbatas: Kopi Luwak"; price = 450000; stock = 1;  category_id = $minuman; description = "Stok 1, untuk mencoba rebutan stok." }
)
foreach ($p in $produk) {
  $r = Invoke-RestMethod -Method Post -Uri "$base/products" -Headers $h -ContentType "application/json" -Body ($p | ConvertTo-Json)
  Write-Host "OK  $($r.data.name)  stok $($r.data.stock)"
}

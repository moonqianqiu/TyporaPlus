// main.node 导出面分析：从字符串表找 NAPI 属性注册用的方法名（只读）
// 用法: node main-node-recon.js <main.node 路径> 或 <Typora安装目录>
// 例:   node main-node-recon.js "D:\Apps\Typora"
const fs = require("fs");
const path = require("path");

if (process.argv.length < 3) {
  console.error("用法: node main-node-recon.js <main.node 路径 | Typora安装目录>");
  console.error('例:   node main-node-recon.js "D:\\Apps\\Typora"');
  process.exit(1);
}
let target = process.argv[2];
if (fs.existsSync(target) && fs.statSync(target).isDirectory()) {
  target = path.join(target, "resources", "app.asar.unpacked", "main.node");
}
if (!fs.existsSync(target)) {
  console.error("找不到 main.node:", target);
  process.exit(1);
}
console.log("分析对象:", target);

const b = fs.readFileSync(target);
const strs = [];
let cur = [];
for (let i = 0; i < b.length; i++) {
  const c = b[i];
  if (c >= 32 && c < 127) cur.push(String.fromCharCode(c));
  else { if (cur.length >= 5) strs.push(cur.join("")); cur = []; }
}
const uniq = [...new Set(strs.filter(s => /^[A-Za-z_][A-Za-z0-9_]{4,39}$/.test(s)))];
console.log("独立可读词:", uniq.length);

// NAPI 属性注册时方法名会以 ASCII 出现；筛出像 API 名的
const apiLike = uniq.filter(s => /^(js|[a-z])[A-Z][a-zA-Z]+$/.test(s) || /^(decrypt|encrypt|verify|sign|license|machine|finger|reg)/i.test(s));
console.log("\n--- 疑似 API 名 ---");
apiLike.forEach(s => console.log("  " + s));

// RSA 相关常量（DER/PEM 特征：asn1 头 30 82）
let keyHits = 0;
for (let i = 0; i < b.length - 4; i++) {
  if (b[i] === 0x30 && b[i+1] === 0x82 && (b[i+2] & 0x80)) {
    const len = (b[i+2] << 8) | b[i+3];
    if (len > 100 && len < 4096) {
      // 看后续是不是模数样的高熵数据
      keyHits++;
      if (keyHits <= 8) console.log(`ASN.1 序列 @${i} len=${len}`);
      i += len;
    }
  }
}
console.log("ASN.1 序列（≥100B）总数:", keyHits, " ← 内嵌公钥/密钥表会在这里");

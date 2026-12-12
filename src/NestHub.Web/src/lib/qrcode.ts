// QR Model 2 版本 1–40 的数据码字数与纠错分块数，按版本号索引。
const levels = [
  { // M
    capacity: [0, 16,28,44,64,86,108,124,154,182,216,254,290,334,365,415,453,507,563,627,669,
      714,782,860,914,1000,1062,1128,1193,1267,1373,1455,1541,1631,1725,1812,1914,1992,2102,2216,2334],
    blocks: [0, 1,1,1,2,2,4,4,4,5,5,5,8,9,9,10,10,11,13,14,16,17,17,18,20,21,23,25,26,28,29,31,33,35,37,38,40,43,45,47,49],
  },
  { // L
    capacity: [0, 19,34,55,80,108,136,156,194,232,274,324,370,428,461,523,589,647,721,795,861,
      932,1006,1094,1174,1276,1370,1468,1531,1631,1735,1843,1955,2071,2191,2306,2434,2566,2702,2812,2956],
    blocks: [0, 1,1,1,1,1,2,2,2,2,4,4,4,4,4,6,6,6,6,7,8,8,9,9,10,12,12,12,13,14,15,16,17,18,19,19,20,21,22,24,25],
  },
]

// 非 ASCII 数据显式指定 UTF-8 ECI 26，长度字段记录字节数。
function encode(bytes: Uint8Array, eci: boolean, version: number, capacity: number) {
  const data = new Uint8Array(capacity)
  let pos = 0
  function write(value: number, width: number) {
    for (let i = width - 1; i >= 0; i--, pos++) data[pos >> 3] |= ((value >> i) & 1) << (7 - (pos & 7))
  }
  if (eci) write(0x71a, 12)
  write(4, 4)
  write(bytes.length, version < 10 ? 8 : 16)
  for (const byte of bytes) write(byte, 8)
  const start = Math.ceil((pos + 4) / 8)
  for (let i = start; i < capacity; i++) data[i] = (i - start) % 2 ? 0x11 : 0xec
  return data
}

// GF(256) 乘法，使用 QR 标准的本原多项式。
function multiply(a: number, b: number) {
  let product = 0
  while (b) {
    if (b & 1) product ^= a
    a = (a << 1) ^ (a & 128 ? 0x11d : 0)
    b >>= 1
  }
  return product
}

// 短块放在长块之前，分别计算 Reed-Solomon 余数，再逐列交织数据与纠错码字。
function interleave(data: Uint8Array, count: number, total: number) {
  const degree = (total - data.length) / count
  const generator = [1]
  for (let i = 0, root = 1; i < degree; i++, root = multiply(root, 2)) {
    generator.push(0)
    for (let j = i + 1; j > 0; j--) generator[j] ^= multiply(generator[j - 1], root)
  }
  const output = new Uint8Array(total)
  const short = Math.floor(data.length / count)
  const shortCount = count - data.length % count
  let offset = 0
  for (let b = 0; b < count; b++) {
    const length = short + Number(b >= shortCount)
    const block = new Uint8Array(length + degree)
    block.set(data.subarray(offset, offset + length))
    for (let i = 0; i < length; i++) {
      output[i * count + b - (i === short ? shortCount : 0)] = data[offset++]
      for (let j = 1; j <= degree; j++) block[i + j] ^= multiply(block[i], generator[j])
    }
    for (let i = 0; i < degree; i++) output[data.length + i * count + b] = block[length + i]
  }
  return output
}

// BCH 编码用于版本和格式信息，width 为校验位数。
function bch(value: number, width: number, polynomial: number) {
  let remainder = value << width
  for (let i = 5; i >= 0; i--) {
    if (remainder & (1 << (width + i))) remainder ^= polynomial << i
  }
  return (value << width) | remainder
}

type Matrix = Int8Array[]

function drawFormat(grid: Matrix, level: number, mask: number) {
  const size = grid.length
  const format = bch(level * 8 + mask, 10, 0x537) ^ 0x5412
  for (let i = 0; i < 15; i++) {
    const bit = (format >> i) & 1
    grid[i < 6 ? i : i < 8 ? i + 1 : size - 15 + i][8] = bit
    grid[8][i < 8 ? size - 1 - i : i === 8 ? 7 : 14 - i] = bit
  }
  grid[size - 8][8] = 1
}

// 先绘制固定图形，-1 标识可写入数据的模块。
function layout(version: number) {
  const size = version * 4 + 17
  const grid = Array.from({ length: size }, () => new Int8Array(size).fill(-1))
  for (let i = 0; i < size; i++) grid[6][i] = grid[i][6] = 1 - i % 2
  function square(cx: number, cy: number, radius: number) {
    for (let y = Math.max(0, cy - radius); y <= Math.min(size - 1, cy + radius); y++) {
      for (let x = Math.max(0, cx - radius); x <= Math.min(size - 1, cx + radius); x++) {
        const distance = Math.max(Math.abs(x - cx), Math.abs(y - cy))
        grid[y][x] = Number(radius === 4 ? distance !== 2 && distance !== 4 : distance !== 1)
      }
    }
  }
  square(3, 3, 4)
  square(size - 4, 3, 4)
  square(3, size - 4, 4)
  if (version > 1) {
    const count = Math.floor(version / 7) + 2
    const step = version === 32 ? 26 : Math.ceil((size - 13) / (2 * (count - 1))) * 2
    const centers = Array.from({ length: count }, (_, i) => i ? size - 7 - (count - 1 - i) * step : 6)
    for (const y of centers) for (const x of centers) {
      if ((x === 6 && (y === 6 || y === size - 7)) || (y === 6 && x === size - 7)) continue
      square(x, y, 2)
    }
  }
  if (version >= 7) {
    const bits = bch(version, 12, 0x1f25)
    for (let i = 0; i < 18; i++) {
      const x = size - 11 + i % 3
      const y = Math.floor(i / 3)
      grid[y][x] = grid[x][y] = (bits >> i) & 1
    }
  }
  drawFormat(grid, 0, 0)
  return grid
}

const masks: Array<(x: number, y: number) => number> = [
  (x, y) => (x + y) % 2,
  (_, y) => y % 2,
  (x) => x % 3,
  (x, y) => (x + y) % 3,
  (x, y) => (Math.floor(y / 2) + Math.floor(x / 3)) % 2,
  (x, y) => (x * y) % 2 + (x * y) % 3,
  (x, y) => ((x * y) % 2 + (x * y) % 3) % 2,
  (x, y) => ((x + y) % 2 + (x * y) % 3) % 2,
]

// 评估连续色块、定位图形相似序列和黑白比例。
function penalty(grid: Matrix) {
  let score = 0
  let dark = 0
  const size = grid.length
  for (let i = 0; i < size; i++) {
    for (const vertical of [false, true]) {
      let last = -1, run = 0, pattern = 0
      for (let j = 0; j < size; j++) {
        const bit = vertical ? grid[j][i] : grid[i][j]
        run = bit === last ? run + 1 : 1
        last = bit
        if (run >= 5) score += run === 5 ? 3 : 1
        pattern = ((pattern << 1) | bit) & 2047
        if (j >= 10 && (pattern === 0x05d || pattern === 0x5d0)) score += 40
        if (vertical) continue
        dark += bit
        if (i && j && bit === grid[i - 1][j] && bit === grid[i][j - 1] && bit === grid[i - 1][j - 1]) score += 3
      }
    }
  }
  return score + 10 * Math.floor(Math.abs(20 * dark / (size * size) - 10))
}

// 由右下起双列往返填充，跳过定时列和固定图形，保留得分最低的掩码。
function place(grid: Matrix, level: number, data: Uint8Array, blocks: number) {
  const size = grid.length
  const cells: number[] = []
  let up = true
  for (let right = size - 1; right > 0; right -= 2) {
    if (right === 6) right--
    for (let i = 0; i < size; i++) {
      const y = up ? size - 1 - i : i
      for (let x = right; x >= right - 1; x--) {
        if (grid[y][x] < 0) cells.push(y * size + x)
      }
    }
    up = !up
  }
  const words = interleave(data, blocks, Math.floor(cells.length / 8))
  let best = grid
  let min = Infinity
  masks.forEach((test, mask) => {
    const candidate = grid.map(row => row.slice())
    drawFormat(candidate, level, mask)
    cells.forEach((cell, i) => {
      const x = cell % size
      const y = Math.floor(cell / size)
      const bit = ((words[i >> 3] ?? 0) >> (7 - i % 8)) & 1
      candidate[y][x] = bit ^ Number(test(x, y) === 0)
    })
    const score = penalty(candidate)
    if (score < min) {
      best = candidate
      min = score
    }
  })
  return best
}

/** 生成带四模块静区的本地 SVG。优先使用 M 级，L 级仍无法容纳时返回空字符串。 */
export function qrCodeSvg(text: string): string {
  if (text.length > 2953) return ''
  const bytes = new TextEncoder().encode(text)
  const eci = bytes.some(byte => byte >= 128)
  for (const [level, { capacity, blocks }] of levels.entries()) {
    const version = capacity.findIndex((n, v) => n * 8 >= bytes.length * 8 + (eci ? 12 : 0) + (v < 10 ? 12 : 20))
    if (version < 0) continue
    const data = encode(bytes, eci, version, capacity[version])
    const grid = place(layout(version), level, data, blocks[version])
    const size = grid.length + 8
    let path = ''
    grid.forEach((row, y) => {
      for (let x = 0; x < row.length; x++) {
        if (!row[x]) continue
        const start = x
        while (row[x + 1]) x++
        const width = x - start + 1
        path += `M${start + 4} ${y + 4}h${width}v1h-${width}z`
      }
    })
    return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${size} ${size}" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="white"/><path d="${path}"/></svg>`
  }
  return ''
}

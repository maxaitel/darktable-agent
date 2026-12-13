// Deterministic test patterns for sensor-dependent darkroom controls.
// Compile only in the test suite, with libtiff from the engine dependencies.
#include <assert.h>
#include <arpa/inet.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <tiffio.h>
#include <unistd.h>

#define W 540
#define H 360
static const uint8_t bayer[] = {0, 1, 1, 2};
static const uint8_t xtrans[] = {1, 0, 1, 1, 2, 1, 2, 1, 2, 0, 1, 0, 1, 0, 1, 1, 2, 1,
                                 1, 2, 1, 1, 0, 1, 0, 1, 0, 2, 1, 2, 1, 2, 1, 1, 0, 1};
static void gainmap(TIFF *t, uint32_t tag, uint32_t planes) {
  if (!TIFFFindField(t, tag, TIFF_ANY)) {
    TIFFFieldInfo field = {tag, TIFF_VARIABLE2, TIFF_VARIABLE2, TIFF_UNDEFINED, FIELD_CUSTOM,
                           1, 1, "OpcodeList"};
    TIFFMergeFieldInfo(t, &field, 1);
  }
  // DNG opcodes are big endian. One map at unit pitch over the whole frame,
  // with a 2x2 grid of 1.5, 1, 1, 1.5 gains and double precision spacing.
  const int embed_lens = tag == TIFFTAG_OPCODELIST3;
  uint32_t words[] = {
    embed_lens ? 2 : 1, 9, 0x01030000, 1, 76 + 4 * 4,
    0, 0, H, W, 0, planes, 1, 1, 2, 2,
    0x3ff00000, 0, 0x3ff00000, 0, 0, 0, 0, 0, 1,
    0x3fc00000, 0x3f800000, 0x3f800000, 0x3fc00000,
    // Optional VignetteRadial correction, k1 = -.25, center = (.5, .5).
    3, 0x01030000, 1, 7 * 8,
    0xbfd00000, 0, 0, 0, 0, 0, 0, 0, 0, 0,
    0x3fe00000, 0, 0x3fe00000, 0
  };
  for (size_t i = 0; i < sizeof(words) / sizeof(words[0]); i++)
    words[i] = htonl(words[i]);
  assert(TIFFSetField(t, tag, (uint32_t)sizeof(words) - (embed_lens ? 0 : 16 + 7 * 8), words));
}
static void make(const char *file, int size, int photometric, int channels) {
  if (!access(file, F_OK))
    exit(EXIT_FAILURE);
  TIFF *t = TIFFOpen(file, "w");
  assert(t);
#define tag(key, ...) assert(TIFFSetField(t, TIFFTAG_##key, __VA_ARGS__))
  tag(SUBFILETYPE, 0);
  tag(IMAGEWIDTH, W);
  tag(IMAGELENGTH, H);
  tag(SAMPLESPERPIXEL, channels);
  tag(BITSPERSAMPLE, 16);
  tag(COMPRESSION, 1);
  tag(PHOTOMETRIC, photometric);
  tag(MAKE, "Synthetic");
  tag(MODEL, file);
  tag(UNIQUECAMERAMODEL, file);
  tag(ORIENTATION, ORIENTATION_TOPLEFT);
  tag(ROWSPERSTRIP, H);
  tag(PLANARCONFIG, 1);
  uint8_t dng[] = {1, 4, 0, 0}, prev[] = {1, 1, 0, 0};
  tag(DNGVERSION, dng);
  tag(DNGBACKWARDVERSION, prev);
  if (size == 2)
    gainmap(t, TIFFTAG_OPCODELIST2, 1);
  if (size == 2 || channels == 3)
    gainmap(t, TIFFTAG_OPCODELIST3, 3);
  if (size) {
    uint16_t dims[2] = {size, size};
    tag(CFAREPEATPATTERNDIM, dims);
    tag(CFAPATTERN, size * size, size == 2 ? bayer : xtrans);
    uint8_t planes[] = {0, 1, 2};
    tag(CFAPLANECOLOR, 3, planes);
    tag(CFALAYOUT, 1);
  }
  if (size || channels == 3) {
    float xyz[] = {.6722, -.0635, -.0963, -.4287, 1.2460, .2028, -.0908, .2162, .5668};
    tag(COLORMATRIX1, 9, xyz);
    tag(CALIBRATIONILLUMINANT1, 21);
    float wb[] = {.53, 1, .67};
    tag(ASSHOTNEUTRAL, 3, wb);
  }
  uint32_t white[] = {16383, 16383, 16383};
  tag(WHITELEVEL, channels, white);
  float black[] = {512, 512, 512};
  tag(BLACKLEVEL, channels, black);
  uint16_t row[3 * W];
  for (int y = 0; y < H; y++) {
    for (int x = 0; x < W; x++)
      for (int c = 0; c < channels; c++) {
        int ch = size ? (size == 2 ? bayer : xtrans)[(y % size) * size + x % size] : c;
        row[channels * x + c] =
            512 + ((x * 16 + y * 7 + 1000 * (x / 90) + 600 * (y / 54) + ch * 600) % 15800);
      }
    assert(TIFFWriteScanline(t, row, y, 0) == 1);
  }
  TIFFClose(t);
}
int main(int argc, char **argv) {
  if (argc != 2 || chdir(argv[1]))
    return EXIT_FAILURE;
  make("bayer.dng", 2, 32803, 1);
  make("xtrans.dng", 6, 32803, 1);
  make("mono.dng", 0, 34892, 1);
  make("rgb.dng", 0, 34892, 3);
  return 0;
}

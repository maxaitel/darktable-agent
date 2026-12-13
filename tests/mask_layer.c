// Compare an exported darktable TIFF mask page to the 16-bit mask_render PNG.
// Read the original samples. An 8-bit RGB conversion would hide edge errors.
#include <assert.h>
#include <png.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <tiffio.h>

int main(int argc, char **argv) {
  assert(argc == 3);
  png_image image = {.version = PNG_IMAGE_VERSION};
  assert(png_image_begin_read_from_file(&image, argv[1]));
  assert(image.format == PNG_FORMAT_LINEAR_Y);
  uint16_t *pixels = malloc(PNG_IMAGE_SIZE(image));
  assert(pixels && png_image_finish_read(&image, NULL, pixels, 0, NULL));

  TIFF *t = TIFFOpen(argv[2], "r");
  assert(t && TIFFNumberOfDirectories(t) == 2 && TIFFSetDirectory(t, 1));
  uint32_t w, h;
  uint16_t bits, channels, format, layout;
  assert(TIFFGetField(t, TIFFTAG_IMAGEWIDTH, &w) && w == image.width);
  assert(TIFFGetField(t, TIFFTAG_IMAGELENGTH, &h) && h == image.height);
  assert(TIFFGetField(t, TIFFTAG_BITSPERSAMPLE, &bits) && bits == 16);
  assert(TIFFGetField(t, TIFFTAG_SAMPLESPERPIXEL, &channels) && channels == 3);
  assert(TIFFGetFieldDefaulted(t, TIFFTAG_SAMPLEFORMAT, &format) && format == SAMPLEFORMAT_UINT);
  assert(TIFFGetFieldDefaulted(t, TIFFTAG_PLANARCONFIG, &layout) && layout == PLANARCONFIG_CONTIG);
  uint16_t *row = _TIFFmalloc(TIFFScanlineSize(t));
  assert(row);
  unsigned changed = 0, peak = 0;
  for (uint32_t y = 0; y < h; y++) {
    assert(TIFFReadScanline(t, row, y, 0) == 1);
    for (uint32_t x = 0; x < w; x++) {
      const uint16_t a = row[3*x];
      assert(a == row[3*x+1] && a == row[3*x+2]);
      unsigned diff = abs((int)a - pixels[(size_t)y*w + x]);
      if (diff) changed++;
      if (diff > peak) peak = diff;
    }
  }
  printf("%u %u\n", changed, peak);
  _TIFFfree(row);
  TIFFClose(t);
  free(pixels);
  png_image_free(&image);
  return 0;
}

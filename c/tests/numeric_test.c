#undef NDEBUG
#include <assert.h>
#include <fenv.h>
#include <locale.h>
#include <stdio.h>
#include <string.h>

#include "cfx.h"

static void assert_float_bits(cfx_value_t *root, const char *key, uint64_t expected) {
    cfx_value_t *value = NULL;
    uint64_t bits = 0;
    assert(cfx_value_table_lookup(root, (const uint8_t *)key, (uint64_t)strlen(key), &value, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_value_get_float_bits(value, &bits) == CFX_STATUS_OK);
    assert(bits == expected);
}

static int select_comma_locale(void) {
    const char *locales[] = {"de_DE.UTF-8", "fr_FR.UTF-8", "German_Germany.1252"};
    for (size_t i = 0; i < sizeof(locales) / sizeof(locales[0]); ++i) {
        if (setlocale(LC_NUMERIC, locales[i]) && strcmp(localeconv()->decimal_point, ",") == 0) {
            return 1;
        }
    }
    return 0;
}

int main(int argc, char **argv) {
    const int comma_locale = argc == 2 && strcmp(argv[1], "--comma-locale") == 0;
    if (comma_locale && !select_comma_locale()) {
        fputs("No comma-decimal locale installed; skipping locale regression.\n", stderr);
        return 77;
    }
    const char *decimal_point = comma_locale ? "," : ".";

    /* The second value is exactly halfway between 1.0 and its successor. */
    const uint8_t source[] =
        "fraction = 3.14\n"
        "tie = 1.00000000000000011102230246251565404236316680908203125\n"
        "zero = -0e999\n";
    const char expected[] = "fraction = 3.14\ntie = 1.0\nzero = -0.0\n";
    fenv_t original;
    assert(fegetenv(&original) == 0);
    assert(fesetround(FE_UPWARD) == 0);
    const int exceptions = fetestexcept(FE_ALL_EXCEPT);

    cfx_instance_t *instance = NULL;
    cfx_document_t *document = NULL;
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1, NULL, &document, NULL) ==
           CFX_STATUS_OK);
    assert(fegetround() == FE_UPWARD && fetestexcept(FE_ALL_EXCEPT) == exceptions);
    assert(strcmp(localeconv()->decimal_point, decimal_point) == 0);

    cfx_value_t *root = NULL;
    assert(cfx_document_root(document, &root) == CFX_STATUS_OK);
    assert_float_bits(root, "fraction", UINT64_C(0x40091eb851eb851f));
    assert_float_bits(root, "tie", UINT64_C(0x3ff0000000000000));
    assert_float_bits(root, "zero", UINT64_C(0x8000000000000000));

    cfx_buffer_t *buffer = NULL;
    const uint8_t *data = NULL;
    uint64_t size = 0;
    assert(cfx_document_to_buffer(document, CFX_OUTPUT_CANONICAL, &buffer, NULL) == CFX_STATUS_OK);
    assert(fegetround() == FE_UPWARD && fetestexcept(FE_ALL_EXCEPT) == exceptions);
    assert(strcmp(localeconv()->decimal_point, decimal_point) == 0);
    assert(cfx_buffer_data(buffer, &data, &size) == CFX_STATUS_OK);
    assert(size == sizeof(expected) - 1 && memcmp(data, expected, sizeof(expected) - 1) == 0);

    assert(cfx_buffer_release(buffer) == CFX_STATUS_OK);
    assert(cfx_document_release(document) == CFX_STATUS_OK);
    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    assert(fesetenv(&original) == 0);
    return 0;
}

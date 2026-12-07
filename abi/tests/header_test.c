#include <stdint.h>

#include <cfx.h>

_Static_assert(sizeof(uint8_t) == 1, "the ABI requires octets");
_Static_assert(sizeof(uint32_t) == 4, "the ABI requires 32-bit integers");
_Static_assert(sizeof(uint64_t) == 8, "the ABI requires 64-bit integers");

void cfx_header_compile_surface(void) {
    cfx_status_t (*create)(uint32_t,
                           cfx_allocate_fn,
                           cfx_deallocate_fn,
                           void *,
                           cfx_instance_t **,
                           cfx_error_t **) = cfx_instance_create;
    cfx_status_t (*parse)(cfx_instance_t *,
                          cfx_mode_t,
                          const uint8_t *,
                          uint64_t,
                          const cfx_parse_options_t *,
                          cfx_config_t **,
                          cfx_error_t **) = cfx_parse_bytes;
    cfx_status_t (*parse_file)(cfx_instance_t *,
                               cfx_mode_t,
                               const char *,
                               const cfx_parse_options_t *,
                               cfx_config_t **,
                               cfx_error_t **) = cfx_parse_file;
    cfx_status_t (*write)(const cfx_config_t *, cfx_write_fn, void *,
                          cfx_error_t **) = cfx_config_encode;
    cfx_status_t (*edit)(cfx_syntax_document_t *, const cfx_path_t *,
                          const cfx_value_builder_t *, uint64_t,
                          cfx_error_t **) = cfx_syntax_document_insert_assignment;
    (void)create;
    (void)parse;
    (void)parse_file;
    (void)write;
    (void)edit;
    (void)cfx_abi_version;
}

int main(void) {
    cfx_header_compile_surface();
    return 0;
}
